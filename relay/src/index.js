// Hands out Apple's provider tokens, so that other people's Doggofon servers can send
// notifications to the app without having the signing key. The notifications themselves go
// from their server straight to Apple and never pass through here.
import { DurableObject } from 'cloudflare:workers'
import { sha256, verify } from './attest.js'

const RENEW = 30 * 60 // Apple allows a new token every 20 minutes at most and accepts one for an hour
const PER_HOUR = 60 // requests of one server
const JOINS_PER_DAY = 50 // for all together
const JOINS_PER_PLACE = 5 // a day from one internet connection
const UNUSUAL = 10 // joins a day about which the admin gets to know
const MAX_SERVERS = 1000
const FORGET = 90 // days after which a server that no longer asks is removed; the app brings it back
const CHALLENGE = 10 * 60 // how long the app has to answer
const MAX_BODY = 32 << 10
const KEY = /^dgf_[A-Za-z0-9_-]{43}$/

const now = () => Math.floor(Date.now() / 1000)
const text = (s) => new TextEncoder().encode(s)
const b64 = (bytes) => btoa(String.fromCharCode(...new Uint8Array(bytes))).replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '')
const digest = async (s) => b64(await crypto.subtle.digest('SHA-256', text(s)))
const bearer = (r) => (r.headers.get('authorization') ?? '').replace(/^Bearer /, '')
const knows = async (given, wanted) => !!wanted && crypto.subtle.timingSafeEqual(text(await digest(given)), text(await digest(wanted)))
const called = (name) => String(name ?? '').replace(/[\p{C}\s]+/gu, ' ').trim().slice(0, 40)
const reply = (body, status = 200) => Response.json(body, { status, headers: { 'cache-control': 'no-store' } })
const problem = (status, error) => reply({ error }, status)

/** A code that only the relay can make, so that nothing has to be kept for strangers. */
async function seal(env, value) {
  const key = await crypto.subtle.importKey('raw', text(env.ADMIN_SECRET), { name: 'HMAC', hash: 'SHA-256' }, false, ['sign'])
  return b64(await crypto.subtle.sign('HMAC', key, text(value)))
}

/** The internet connection of a request; a home has a whole /64 of IPv6. */
function place(ip) {
  if (!ip.includes(':')) return ip
  const [front, back] = ip.toLowerCase().split('::').map((s) => (s ? s.split(':') : []))
  const all = back ? [...front, ...Array(Math.max(0, 8 - front.length - back.length)).fill('0'), ...back] : front
  return all.slice(0, 4).map((g) => g.replace(/^0+(?=.)/, '')).join(':')
}

async function challenge(env) {
  const value = `${now()}.${b64(crypto.getRandomValues(new Uint8Array(16)))}`
  return `${value}.${await seal(env, 'challenge ' + value)}`
}

/** Whether the genuine app on a genuine device answers a challenge that was made here just now. */
async function genuine(env, { challenge, key, statement }) {
  try {
    const [, value, made, sealed] = challenge.match(/^((\d+)\.[\w-]+)\.([\w-]+)$/)
    if (!(await knows(sealed, await seal(env, 'challenge ' + value)))) return false
    const age = now() - Number(made)
    if (age < 0 || age > CHALLENGE) return false
    verify({ key, statement, hash: sha256(challenge), app: `${env.APNS_TEAM_ID}.${env.APNS_TOPIC}`, root: env.ATTEST_ROOT })
    return true
  } catch (e) {
    console.warn('refused', e.message)
    return false
  }
}

/** Signs the token with which Apple recognises the app's maker. */
export async function sign(env, issued) {
  const der = Uint8Array.from(atob(env.APNS_KEY.replace(/-----[^-]+-----|\s/g, '')), (c) => c.charCodeAt(0))
  const key = await crypto.subtle.importKey('pkcs8', der, { name: 'ECDSA', namedCurve: 'P-256' }, false, ['sign'])
  const unsigned = [{ alg: 'ES256', kid: env.APNS_KEY_ID }, { iss: env.APNS_TEAM_ID, iat: issued }].map((v) => b64(text(JSON.stringify(v)))).join('.')
  return unsigned + '.' + b64(await crypto.subtle.sign({ name: 'ECDSA', hash: 'SHA-256' }, key, text(unsigned)))
}

export default {
  async fetch(request, env) {
    const { pathname, host } = new URL(request.url)
    if (pathname === '/healthz') return new Response('ok')
    const from = place(request.headers.get('cf-connecting-ip') ?? '')
    if (!(await env.VISITS.limit({ key: from })).success) return problem(429, 'too_many')
    if (request.body && !(Number(request.headers.get('content-length') ?? Infinity) <= MAX_BODY)) return problem(413, 'too_large')
    const body = request.body ? ((await request.json().catch(() => null)) ?? {}) : {}
    const relay = () => env.RELAY.get(env.RELAY.idFromName('relay'), { locationHint: 'weur' })
    const done = () => new Response(null, { status: 204 })

    if (pathname === '/token' && request.method === 'POST') {
      if (!KEY.test(bearer(request))) return problem(401, 'unknown')
      const out = await relay().token(await digest(bearer(request)), called(body.name))
      return out.error ? problem(out.status, out.error) : reply(out)
    }
    // The app gets a challenge, has Apple confirm that it is genuine and gives the answer to its
    // server, which introduces itself with it and gets a key of its own.
    if (pathname === '/challenge' && request.method === 'POST') return reply({ challenge: await challenge(env) })
    if (pathname === '/join' && request.method === 'POST') {
      if (!(await genuine(env, body))) return problem(422, 'not_genuine')
      const secret = 'dgf_' + b64(crypto.getRandomValues(new Uint8Array(32)))
      // The challenge can be used once, however its proof is written.
      const error = await relay().join(called(body.name), await digest(secret), await digest(body.challenge), await seal(env, 'place ' + from))
      return error ? problem(503, error) : reply({ key: `${secret}@${host}` })
    }

    const [path, id] = pathname.match(/^\/(?:servers(?:\/(\d+))?|joining)$/) ?? []
    if (!path) return problem(404, 'not_found')
    if (!(await knows(bearer(request), env.ADMIN_SECRET))) return problem(401, 'refused')
    if (path === '/joining') {
      if (request.method === 'GET') return reply(await relay().joining())
      if (request.method !== 'PUT') return problem(405, 'not_found')
      if (typeof body.open !== 'boolean') return problem(400, 'bad_request')
      await relay().open(body.open)
      return done()
    }
    if (id === undefined && request.method === 'GET') return reply(await relay().list())
    if (id && request.method === 'PUT') {
      if (typeof body.blocked !== 'boolean') return problem(400, 'bad_request')
      await relay().block(Number(id), body.blocked)
      return done()
    }
    if (id && request.method === 'DELETE') {
      await relay().remove(Number(id))
      return done()
    }
    return problem(405, 'not_found')
  },
}

/** The one place that knows the servers and the current token. */
export class Relay extends DurableObject {
  constructor(ctx, env) {
    super(ctx, env)
    this.sql = ctx.storage.sql
    this.sql.exec(`CREATE TABLE IF NOT EXISTS servers (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, hash TEXT NOT NULL UNIQUE, created INTEGER NOT NULL,
      seen INTEGER NOT NULL DEFAULT 0, hour INTEGER NOT NULL DEFAULT 0, used INTEGER NOT NULL DEFAULT 0, blocked INTEGER NOT NULL DEFAULT 0);
      DROP TABLE IF EXISTS joins;
      CREATE TABLE IF NOT EXISTS proofs (proof TEXT PRIMARY KEY, place TEXT NOT NULL, at INTEGER NOT NULL);
      CREATE TABLE IF NOT EXISTS closed (one INTEGER PRIMARY KEY CHECK (one=1));
      CREATE TABLE IF NOT EXISTS current (one INTEGER PRIMARY KEY CHECK (one=1), signer TEXT NOT NULL, issued INTEGER NOT NULL, token TEXT NOT NULL)`)
    if (!this.sql.exec("SELECT 1 FROM pragma_table_info('servers') WHERE name='blocked'").toArray().length) this.sql.exec('ALTER TABLE servers ADD COLUMN blocked INTEGER NOT NULL DEFAULT 0')
  }

  async token(hash, name) {
    const [server] = this.sql.exec('SELECT id, name, hour, used, blocked FROM servers WHERE hash=?', hash).toArray()
    if (!server) return { status: 401, error: 'unknown' } // it may introduce itself again
    if (server.blocked) return { status: 403, error: 'blocked' }
    const hour = Math.floor(now() / 3600)
    const used = server.hour === hour ? server.used + 1 : 1
    if (used > PER_HOUR) return { status: 429, error: 'too_many' }
    this.sql.exec('UPDATE servers SET name=?, seen=?, hour=?, used=? WHERE id=?', name || server.name, now(), hour, used, server.id)
    const current = await this.current()
    return { token: current.token, topic: this.env.APNS_TOPIC, age: Math.max(0, now() - current.issued) }
  }

  /** Everybody gets the same token until it is time for a new one. */
  current() {
    return this.ctx.blockConcurrencyWhile(async () => {
      const signer = await digest([this.env.APNS_KEY, this.env.APNS_KEY_ID, this.env.APNS_TEAM_ID].join('\n'))
      const [old] = this.sql.exec('SELECT issued, token FROM current WHERE signer=? AND issued>?', signer, now() - RENEW).toArray()
      if (old) return old
      const issued = now()
      const token = await sign(this.env, issued)
      this.sql.exec('INSERT OR REPLACE INTO current VALUES (1,?,?,?)', signer, issued, token)
      return { issued, token }
    })
  }

  list() {
    return this.sql.exec('SELECT id, name, created, seen, blocked FROM servers ORDER BY name COLLATE NOCASE, id').toArray().map((s) => ({ ...s, blocked: !!s.blocked }))
  }

  /** Whether new servers are let in, and how many came within a day. */
  joining() {
    const [{ today }] = this.sql.exec('SELECT count(*) AS today FROM proofs WHERE at>?', now() - 86400).toArray()
    return { open: !this.sql.exec('SELECT 1 FROM closed').toArray().length, today, unusual: today >= UNUSUAL }
  }

  open(on) {
    this.sql.exec(on ? 'DELETE FROM closed' : 'INSERT OR IGNORE INTO closed VALUES (1)')
  }

  join(name, hash, proof, place) {
    this.sql.exec('DELETE FROM proofs WHERE at<=?', now() - 86400)
    this.sql.exec('DELETE FROM servers WHERE blocked=0 AND max(seen, created)<?', now() - FORGET * 86400)
    const { open, today } = this.joining()
    if (!open) return 'closed'
    if (this.sql.exec('SELECT 1 FROM proofs WHERE proof=?', proof).toArray().length) return 'used'
    const [{ here }] = this.sql.exec('SELECT count(*) AS here FROM proofs WHERE place=?', place).toArray()
    if (here >= JOINS_PER_PLACE || today >= JOINS_PER_DAY || this.list().length >= MAX_SERVERS) return 'too_many'
    this.sql.exec('INSERT INTO proofs VALUES (?,?,?)', proof, place, now())
    this.sql.exec('INSERT INTO servers (name, hash, created) VALUES (?,?,?)', name || '?', hash, now())
    return ''
  }

  block(id, blocked) {
    this.sql.exec('UPDATE servers SET blocked=? WHERE id=?', blocked ? 1 : 0, id)
  }

  remove(id) {
    this.sql.exec('DELETE FROM servers WHERE id=?', id)
  }
}
