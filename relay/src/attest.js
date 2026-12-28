// Checks Apple's App Attest: a statement that a request comes from the genuine app on a genuine
// device. The steps are those of Apple's "Validating apps that connect to your server".
import { createHash, X509Certificate } from 'node:crypto'

/** Apple App Attestation Root CA, https://www.apple.com/certificateauthority/private/ */
const APPLE = `-----BEGIN CERTIFICATE-----
MIICITCCAaegAwIBAgIQC/O+DvHN0uD7jG5yH2IXmDAKBggqhkjOPQQDAzBSMSYw
JAYDVQQDDB1BcHBsZSBBcHAgQXR0ZXN0YXRpb24gUm9vdCBDQTETMBEGA1UECgwK
QXBwbGUgSW5jLjETMBEGA1UECAwKQ2FsaWZvcm5pYTAeFw0yMDAzMTgxODMyNTNa
Fw00NTAzMTUwMDAwMDBaMFIxJjAkBgNVBAMMHUFwcGxlIEFwcCBBdHRlc3RhdGlv
biBSb290IENBMRMwEQYDVQQKDApBcHBsZSBJbmMuMRMwEQYDVQQIDApDYWxpZm9y
bmlhMHYwEAYHKoZIzj0CAQYFK4EEACIDYgAERTHhmLW07ATaFQIEVwTtT4dyctdh
NbJhFs/Ii2FdCgAHGbpphY3+d8qjuDngIN3WVhQUBHAoMeQ/cLiP1sOUtgjqK9au
Yen1mMEvRq9Sk3Jm5X8U62H+xTD3FE9TgS41o0IwQDAPBgNVHRMBAf8EBTADAQH/
MB0GA1UdDgQWBBSskRBTM72+aEH/pwyp5frq5eWKoTAOBgNVHQ8BAf8EBAMCAQYw
CgYIKoZIzj0EAwMDaAAwZQIwQgFGnByvsiVbpTKwSga0kP0e8EeDS4+sQmTvb7vn
53O5+FRXgeLhpJ06ysC5PrOyAjEAp5U4xDgEgllF7En3VcE3iexZZtKeYnpqtijV
oyFraWVIyd/dganmrduC1bmTBGwD
-----END CERTIFICATE-----`
const PRODUCTION = Buffer.from('appattest\0\0\0\0\0\0\0')
const NONCE = Buffer.from('2a864886f763640802', 'hex') // 1.2.840.113635.100.8.2
const EXTENSIONS = 0xa3

export const sha256 = (...parts) => parts.reduce((h, p) => h.update(p), createHash('sha256')).digest()

/** The few kinds of CBOR that a statement consists of: byte strings, texts, lists and maps. */
function cbor(bytes) {
  let at = 0
  const take = (n) => {
    if (at + n > bytes.length) throw new Error('cbor: too short')
    return bytes.subarray(at, (at += n))
  }
  const read = (depth) => {
    if (depth > 4) throw new Error('cbor: too deep')
    const [head] = take(1)
    let n = head & 31
    if (n >= 24 && n <= 26) n = take(1 << (n - 24)).reduce((sum, b) => sum * 256 + b, 0)
    else if (n > 26) throw new Error('cbor: size')
    const kind = head >> 5
    if (kind === 2) return take(n)
    if (kind === 3) return take(n).toString('utf8')
    if (n > 8) throw new Error('cbor: too many')
    if (kind === 4) return Array.from({ length: n }, () => read(depth + 1))
    if (kind === 5) return new Map(Array.from({ length: n }, () => [read(depth + 1), read(depth + 1)]))
    throw new Error('cbor: kind')
  }
  const out = read(0)
  if (at !== bytes.length) throw new Error('cbor: too long')
  return out
}

/** The elements of a DER value, one after the other. */
function der(bytes) {
  const out = []
  for (let at = 0; at < bytes.length; ) {
    const tag = bytes[at++]
    let size = bytes[at++]
    if (size > 127) {
      const more = size & 127
      if (more < 1 || more > 3) throw new Error('der: size')
      size = 0
      for (let i = 0; i < more; i++) size = size * 256 + bytes[at++]
    }
    if (!(at + size <= bytes.length)) throw new Error('der: too short')
    out.push({ tag, body: bytes.subarray(at, (at += size)) })
  }
  return out
}

/** What Apple signed for this one statement: SEQUENCE { [1] { OCTET STRING } } in an extension. */
function nonceOf(certificate) {
  const first = (bytes) => der(bytes)[0].body
  const list = der(first(first(certificate))).find((e) => e.tag === EXTENSIONS)
  for (const { body } of der(first(list.body))) {
    const parts = der(body)
    if (parts[0].body.equals(NONCE)) return first(first(first(parts.at(-1).body)))
  }
  throw new Error('no nonce')
}

/** Throws unless the statement is genuine, belongs to this app and was made for this hash of a challenge. */
export function verify({ key, statement, hash, app, root = APPLE, at = new Date() }) {
  const must = (ok, what) => {
    if (!ok) throw new Error(what)
  }
  const id = Buffer.from(key, 'base64')
  const object = cbor(Buffer.from(statement, 'base64'))
  must(object.get('fmt') === 'apple-appattest', 'format')
  const chain = object.get('attStmt').get('x5c')
  must(chain.length === 2, 'chain')
  const [leaf, between, top] = [...chain, root].map((c) => new X509Certificate(c))
  for (const c of [leaf, between, top]) must(new Date(c.validFrom) <= at && at <= new Date(c.validTo), 'expired')
  must(between.ca && !leaf.ca, 'authority')
  must(leaf.checkIssued(between) && leaf.verify(between.publicKey), 'leaf')
  must(between.checkIssued(top) && between.verify(top.publicKey), 'intermediate')

  const data = object.get('authData')
  must(nonceOf(leaf.raw).equals(sha256(data, hash)), 'nonce')
  const { x, y } = leaf.publicKey.export({ format: 'jwk' })
  must(id.length === 32 && sha256(Buffer.of(4), Buffer.from(x, 'base64url'), Buffer.from(y, 'base64url')).equals(id), 'key')
  must(data.subarray(0, 32).equals(sha256(app)), 'app')
  must(data.readUInt32BE(33) === 0, 'counter')
  must(data.subarray(37, 53).equals(PRODUCTION), 'environment')
  must(data.readUInt16BE(53) === 32 && data.subarray(55, 87).equals(id), 'credential')
}
