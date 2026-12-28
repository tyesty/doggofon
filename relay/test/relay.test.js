// Runs the relay in Cloudflare's own runtime with a key made for the test.
import assert from 'node:assert/strict'
import { generateKeyPairSync, verify } from 'node:crypto'
import { after, before, test } from 'node:test'
import { unstable_startWorker } from 'wrangler'

const { privateKey, publicKey } = generateKeyPairSync('ec', { namedCurve: 'P-256' })
const secret = 'only-for-this-test'
const code = 'part-of-the-app'
const join = async (name) => (await call('POST', '/join', code, { name })).body.key.split('@')[0]
let worker
const call = async (method, path, bearer, body) => {
  const r = await worker.fetch('http://relay.test' + path, { method, headers: { authorization: 'Bearer ' + bearer }, body: body && JSON.stringify(body) })
  return { status: r.status, body: r.status === 204 ? null : await r.json() }
}

before(async () => {
  const plain = (value) => ({ type: 'plain_text', value })
  worker = await unstable_startWorker({
    config: new URL('../wrangler.jsonc', import.meta.url).pathname,
    dev: { persist: false, server: { port: 0 }, logLevel: 'error', inspector: false },
    bindings: { APNS_KEY: plain(privateKey.export({ type: 'pkcs8', format: 'pem' })), APNS_KEY_ID: plain('KEY1234567'), APNS_TEAM_ID: plain('TEAM123456'), ADMIN_SECRET: plain(secret), JOIN_CODE: plain(code) },
  })
})
after(() => worker.dispose())

test('only the admin sees and changes servers', async () => {
  for (const [method, path] of [['GET', '/servers'], ['PUT', '/servers/1'], ['DELETE', '/servers/1'], ['POST', '/join']])
    for (const s of ['', 'wrong', method === 'POST' ? secret : code]) assert.equal((await call(method, path, s, method === 'GET' ? undefined : { name: 'x' })).status, 401)
  assert.equal((await call('GET', '/serversx', secret)).status, 404)
})

test('a server gets a token that Apple can check, and none after its removal', async () => {
  const made = await call('POST', '/join', code, { name: ' Bello \n' })
  assert.match(made.body.key, /^dgf_[\w-]{43}@push\.hellanstein\.de$/)
  const key = made.body.key.split('@')[0]

  const first = await call('POST', '/token', key)
  assert.equal(first.status, 200)
  assert.equal(first.body.topic, 'dev.tyesty.kaz')
  assert.ok(first.body.age < 5)
  const [head, claims, signature] = first.body.token.split('.')
  assert.deepEqual(JSON.parse(Buffer.from(head, 'base64url')), { alg: 'ES256', kid: 'KEY1234567' })
  assert.equal(JSON.parse(Buffer.from(claims, 'base64url')).iss, 'TEAM123456')
  assert.ok(verify('sha256', Buffer.from(`${head}.${claims}`), { key: publicKey, dsaEncoding: 'ieee-p1363' }, Buffer.from(signature, 'base64url')))

  // Apple refuses tokens that change too often, so everybody shares one.
  const other = await join('Bello')
  const all = await Promise.all([key, other, key, other].map((k) => call('POST', '/token', k, { name: k === key ? 'Luna' : 'Bello' })))
  for (const r of all) assert.equal(r.body.token, first.body.token)

  const list = (await call('GET', '/servers', secret)).body
  assert.deepEqual(list.map((s) => s.name), ['Bello', 'Luna'])
  assert.ok(list[0].seen > 0)
  assert.ok(!JSON.stringify(list).includes('hash'))
  assert.equal((await call('DELETE', `/servers/${list.find((s) => s.name === 'Luna').id}`, secret)).status, 204)
  assert.equal((await call('POST', '/token', key)).body.error, 'unknown')
  assert.equal((await call('POST', '/token', other)).status, 200)
})

test('an unknown key and too many requests are refused', async () => {
  assert.equal((await call('POST', '/token', 'dgf_' + 'a'.repeat(43))).status, 401)
  assert.equal((await call('POST', '/token', 'nonsense')).status, 401)
  const key = await join('Clara')
  const status = (await Promise.all(Array.from({ length: 61 }, () => call('POST', '/token', key)))).map((r) => r.status)
  assert.equal(status.filter((s) => s === 200).length, 60)
  assert.equal(status.filter((s) => s === 429).length, 1)
})

test('a blocked server gets nothing until it is allowed again', async () => {
  const key = await join('Rex')
  const { id } = (await call('GET', '/servers', secret)).body.find((s) => s.name === 'Rex')
  assert.equal((await call('PUT', `/servers/${id}`, secret, { blocked: 'yes' })).status, 400)
  assert.equal((await call('PUT', `/servers/${id}`, secret, { blocked: true })).status, 204)
  const no = await call('POST', '/token', key)
  assert.deepEqual([no.status, no.body.error], [403, 'blocked'])
  assert.equal((await call('GET', '/servers', secret)).body.find((s) => s.id === id).blocked, true)
  assert.equal((await call('PUT', `/servers/${id}`, secret, { blocked: false })).status, 204)
  assert.equal((await call('POST', '/token', key)).status, 200)
})

test('only so many servers can join on one day', async () => {
  const status = []
  for (let i = 0; i < 20; i++) status.push((await call('POST', '/join', code, { name: 'x' })).status)
  assert.equal(status.filter((s) => s === 200).length, 16)
  assert.equal(status.at(-1), 429)
})
