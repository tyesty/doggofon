// Runs the relay in Cloudflare's own runtime with keys and certificates made for the test.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash, generateKeyPairSync, verify } from 'node:crypto'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join as at } from 'node:path'
import { after, before, test } from 'node:test'
import { unstable_startWorker } from 'wrangler'
import * as attest from '../src/attest.js'

const { privateKey, publicKey } = generateKeyPairSync('ec', { namedCurve: 'P-256' })
const secret = 'only-for-this-test'
const app = 'TEAM123456.dev.tyesty.kaz'
const dir = mkdtempSync(at(tmpdir(), 'relay-'))
const file = (name) => at(dir, name)
const sha = (...parts) => createHash('sha256').update(Buffer.concat(parts.map((p) => Buffer.from(p)))).digest()
const openssl = (...args) => execFileSync('openssl', args, { stdio: ['ignore', 'pipe', 'pipe'] })

/** Certificates like Apple's, with a root of our own. */
function certificate(name, by, extensions) {
  openssl('ecparam', '-name', 'prime256v1', '-genkey', '-noout', '-out', file(name + '.key'))
  openssl('req', '-new', '-key', file(name + '.key'), '-subj', '/CN=' + name, '-out', file(name + '.csr'))
  writeFileSync(file(name + '.ext'), extensions)
  const signer = by ? ['-CA', file(by + '.pem'), '-CAkey', file(by + '.key'), '-set_serial', String(Math.floor(Math.random() * 1e9))] : ['-signkey', file(name + '.key')]
  openssl('x509', '-req', '-in', file(name + '.csr'), ...signer, '-days', '2', '-extfile', file(name + '.ext'), '-out', file(name + '.pem'))
  return Buffer.from(readFileSync(file(name + '.pem'), 'utf8').replace(/-----[^-]+-----|\s/g, ''), 'base64')
}

const size = (kind, n) => (n < 24 ? Buffer.of((kind << 5) | n) : n < 256 ? Buffer.of((kind << 5) | 24, n) : Buffer.of((kind << 5) | 25, n >> 8, n & 255))
const bytes = (b) => Buffer.concat([size(2, b.length), b])
const word = (s) => Buffer.concat([size(3, s.length), Buffer.from(s)])

/** What the app would get from Apple. */
function statement(challenge, { id = app, from = 'between', counter = 0, place = 'appattest\0\0\0\0\0\0\0', nonce, chain } = {}) {
  // The key has to exist before the certificate, because its hash is part of what is signed.
  openssl('ecparam', '-name', 'prime256v1', '-genkey', '-noout', '-out', file('leaf.key'))
  const point = openssl('ec', '-in', file('leaf.key'), '-pubout', '-outform', 'DER').subarray(-65)
  const key = sha(point)
  const count = Buffer.alloc(4)
  count.writeUInt32BE(counter)
  const data = Buffer.concat([sha(id), Buffer.of(0x40), count, Buffer.from(place), Buffer.of(0, 32), key])
  openssl('req', '-new', '-key', file('leaf.key'), '-subj', '/CN=leaf', '-out', file('leaf.csr'))
  writeFileSync(file('leaf.ext'), `basicConstraints=critical,CA:false\n1.2.840.113635.100.8.2=DER:3024a1220420${nonce ?? sha(data, sha(challenge)).toString('hex')}\n`)
  openssl('x509', '-req', '-in', file('leaf.csr'), '-CA', file(from + '.pem'), '-CAkey', file(from + '.key'), '-set_serial', '7', '-days', '2', '-extfile', file('leaf.ext'), '-out', file('leaf.pem'))
  const pem = (name) => Buffer.from(readFileSync(file(name + '.pem'), 'utf8').replace(/-----[^-]+-----|\s/g, ''), 'base64')
  const certificates = chain ?? ['leaf', from]
  const object = Buffer.concat([size(5, 3), word('fmt'), word('apple-appattest'), word('attStmt'), size(5, 2), word('x5c'), size(4, certificates.length), ...certificates.map((c) => bytes(pem(c))),
    word('receipt'), bytes(Buffer.from('receipt')), word('authData'), bytes(data)])
  return { challenge, key: key.toString('base64'), statement: object.toString('base64') }
}

let worker
const call = async (method, path, bearer, body, ip = '203.0.113.1') => {
  const r = await worker.fetch('http://relay.test' + path, { method, headers: { authorization: 'Bearer ' + bearer, 'cf-connecting-ip': ip }, body: body && JSON.stringify(body) })
  return { status: r.status, body: r.status === 204 ? null : await r.json() }
}
let places = 0
const somewhere = () => `198.51.100.${++places}`
const introduce = async (name, options = {}, ip = somewhere()) => {
  const { challenge } = (await call('POST', '/challenge', '', undefined, ip)).body
  const proof = statement(options.challenge ?? challenge, options)
  return { proof, ...(await call('POST', '/join', '', { ...proof, ...options.change, name }, ip)) }
}
const join = async (name) => (await introduce(name)).body.key.split('@')[0]

before(async () => {
  certificate('root', '', 'basicConstraints=critical,CA:true\n')
  certificate('between', 'root', 'basicConstraints=critical,CA:true\n')
  certificate('stranger', '', 'basicConstraints=critical,CA:true\n')
  certificate('device', 'between', 'basicConstraints=critical,CA:false\n')
  const plain = (value) => ({ type: 'plain_text', value })
  worker = await unstable_startWorker({
    config: new URL('../wrangler.jsonc', import.meta.url).pathname,
    dev: { persist: false, server: { port: 0 }, logLevel: 'error', inspector: false },
    bindings: {
      APNS_KEY: plain(privateKey.export({ type: 'pkcs8', format: 'pem' })), APNS_KEY_ID: plain('KEY1234567'), APNS_TEAM_ID: plain('TEAM123456'),
      ADMIN_SECRET: plain(secret), ATTEST_ROOT: plain(readFileSync(file('root.pem'), 'utf8')),
    },
  })
})
after(async () => {
  await worker.dispose()
  rmSync(dir, { recursive: true })
})

test("Apple's own example is genuine, and every change to it is not", () => {
  const { app, challenge, key, statement } = JSON.parse(readFileSync(new URL('apple-example.json', import.meta.url)))
  // Contrary to its text, the example uses the challenge itself and not its hash.
  const good = { app, hash: Buffer.from(challenge), key, statement, at: new Date('2026-04-21') }
  attest.verify(good)
  const other = Buffer.from(statement, 'base64')
  other[other.length - 100] ^= 1
  for (const change of [{ app: app + 'x' }, { hash: sha(challenge) }, { key: sha('x').toString('base64') }, { key: '' }, { at: new Date('2027-01-01') }, { root: readFileSync(file('root.pem')) }, { statement: other.toString('base64') }, { statement: '' }])
    assert.throws(() => attest.verify({ ...good, ...change }), undefined, JSON.stringify(change).slice(0, 60))
  for (let i = 0; i < 400; i += 7) assert.throws(() => attest.verify({ ...good, statement: Buffer.from(statement, 'base64').subarray(0, i * 14).toString('base64') }))
})

test('only the genuine app introduces a server, and only once', async () => {
  const hex = 'ab'.repeat(32)
  for (const [what, options] of Object.entries({
    'another app': { id: 'OTHER12345.dev.tyesty.kaz' },
    'signed by somebody else': { from: 'stranger' },
    'signed by a device': { from: 'device' },
    'a chain with more in it': { from: 'device', chain: ['leaf', 'device', 'between'] },
    'a used key': { counter: 1 },
    'a development build': { place: 'appattestdevelop' },
    'an answer to something else': { nonce: hex },
    'a challenge of its own': { challenge: `${Math.floor(Date.now() / 1000)}.abc.def` },
    'another key': { change: { key: sha('x').toString('base64') } },
    'nothing at all': { change: { key: undefined, statement: undefined, challenge: undefined } },
    'wrong kinds': { change: { key: 5, statement: {}, challenge: [] } },
  }))
    assert.deepEqual([what, (await introduce('x', options)).status], [what, 422])
  const { status, body, proof } = await introduce(' Bello \n')
  assert.equal(status, 200)
  assert.match(body.key, /^dgf_[\w-]{43}@push\.hellanstein\.de$/)
  assert.deepEqual((await call('POST', '/join', '', { ...proof, name: 'again' }, somewhere())).body, { error: 'used' })
  assert.deepEqual((await call('GET', '/servers', secret)).body.map((s) => s.name), ['Bello'])
  assert.equal((await call('POST', '/join', 'x', { name: 'x'.repeat(40000) }, somewhere())).status, 413)
  assert.equal((await call('POST', '/join', 'x', null, somewhere())).status, 422)
})

test('only the admin sees and changes servers', async () => {
  for (const [method, path] of [['GET', '/servers'], ['PUT', '/servers/1'], ['DELETE', '/servers/1'], ['GET', '/joining'], ['PUT', '/joining']])
    for (const s of ['', 'wrong']) assert.equal((await call(method, path, s, method === 'GET' ? undefined : { open: false, blocked: true })).status, 401)
  assert.equal((await call('GET', '/serversx', secret)).status, 404)
})

test('a server gets a token that Apple can check, and none after its removal', async () => {
  const key = await join('Luna')
  const first = await call('POST', '/token', key)
  assert.equal(first.status, 200)
  assert.equal(first.body.topic, 'dev.tyesty.kaz')
  assert.ok(first.body.age < 5)
  const [head, claims, signature] = first.body.token.split('.')
  assert.deepEqual(JSON.parse(Buffer.from(head, 'base64url')), { alg: 'ES256', kid: 'KEY1234567' })
  assert.equal(JSON.parse(Buffer.from(claims, 'base64url')).iss, 'TEAM123456')
  assert.ok(verify('sha256', Buffer.from(`${head}.${claims}`), { key: publicKey, dsaEncoding: 'ieee-p1363' }, Buffer.from(signature, 'base64url')))

  // Apple refuses tokens that change too often, so everybody shares one.
  const other = await join('Balu')
  const all = await Promise.all([key, other, key, other].map((k) => call('POST', '/token', k, { name: k === key ? 'Lunis' : 'Balu' })))
  for (const r of all) assert.equal(r.body.token, first.body.token)

  const list = (await call('GET', '/servers', secret)).body
  const lunis = list.find((s) => s.name === 'Lunis')
  assert.ok(lunis.seen > 0)
  assert.ok(!JSON.stringify(list).includes('hash'))
  assert.equal((await call('DELETE', `/servers/${lunis.id}`, secret)).status, 204)
  assert.equal((await call('POST', '/token', key)).body.error, 'unknown')
  assert.equal((await call('POST', '/token', other)).status, 200)
})

test('a blocked server gets nothing until it is allowed again', async () => {
  const key = await join('Rex')
  const { id } = (await call('GET', '/servers', secret)).body.find((s) => s.name === 'Rex')
  assert.equal((await call('PUT', `/servers/${id}`, secret, { blocked: 'yes' })).status, 400)
  assert.equal((await call('PUT', `/servers/${id}`, secret, { blocked: true })).status, 204)
  const no = await call('POST', '/token', key)
  assert.deepEqual([no.status, no.body.error], [403, 'blocked'])
  assert.equal((await call('PUT', `/servers/${id}`, secret, { blocked: false })).status, 204)
  assert.equal((await call('POST', '/token', key)).status, 200)
})

test('the admin can shut the door without touching the servers that are in', async () => {
  const key = await join('Emma')
  assert.equal((await call('PUT', '/joining', secret, { open: 'no' })).status, 400)
  assert.equal((await call('PUT', '/joining', secret, { open: false })).status, 204)
  assert.equal((await call('GET', '/joining', secret)).body.open, false)
  assert.deepEqual((await introduce('Paul')).body, { error: 'closed' })
  assert.equal((await call('POST', '/token', key)).status, 200)
  assert.equal((await call('PUT', '/joining', secret, { open: true })).status, 204)
  assert.equal((await introduce('Paul')).status, 200)
})

test('one internet connection can only introduce a few servers', async () => {
  const status = []
  // Every home has a whole /64 of IPv6.
  for (let i = 1; i <= 6; i++) status.push((await introduce('home', {}, `2001:db8:0:1::${i}`)).status)
  assert.deepEqual(status, [200, 200, 200, 200, 200, 503])
  assert.equal((await introduce('neighbour', {}, '2001:db8:0:2::1')).status, 200)
  const { today, unusual } = (await call('GET', '/joining', secret)).body
  assert.ok(today >= 10 && unusual)
})

test('unknown keys and too many requests are refused', async () => {
  assert.equal((await call('POST', '/token', 'dgf_' + 'a'.repeat(43), undefined, somewhere())).status, 401)
  assert.equal((await call('POST', '/token', 'nonsense', undefined, somewhere())).status, 401)
  const key = await join('Clara')
  const status = (await Promise.all(Array.from({ length: 61 }, () => call('POST', '/token', key, undefined, somewhere())))).map((r) => r.status)
  assert.deepEqual([200, 429].map((n) => status.filter((s) => s === n).length), [60, 1])
  const loud = somewhere()
  const flood = (await Promise.all(Array.from({ length: 70 }, () => call('POST', '/token', 'nonsense', undefined, loud)))).map((r) => r.status)
  assert.ok(flood.includes(429))
})
