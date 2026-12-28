// Hands out Apple's provider tokens, so that other people's Doggofon servers can send
// notifications to the app without having the signing key. The notifications themselves go
// from their server straight to Apple and never pass through here.
import { DurableObject } from 'cloudflare:workers'

const RENEW = 30 * 60 // Apple allows a new token every 20 minutes at most and accepts one for an hour
const PER_HOUR = 60 // requests of one server
const JOINS_PER_DAY = 20 // for all together
const MAX_SERVERS = 200
const KEY = /^dgf_[A-Za-z0-9_-]{43}$/

const now = () => Math.floor(Date.now() / 1000)
const text = (s) => new TextEncoder().encode(s)
const b64 = (bytes) => btoa(String.fromCharCode(...new Uint8Array(bytes))).replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '')
const digest = async (s) => b64(await crypto.subtle.digest('SHA-256', text(s)))
const bearer = (r) => (r.headers.get('authorization') ?? '').replace(/^Bearer /, '')
/** The access code only keeps strangers out who never had the app; the secret of the admin is a real one. */
const knows = async (given, wanted) => !!wanted && crypto.subtle.timingSafeEqual(text(await digest(given)), text(await digest(wanted)))
const called = async (request) => String((await request.json().catch(() => ({})))?.name ?? '').replace(/[\p{C}\s]+/gu, ' ').trim().slice(0, 40)
const reply = (body, status = 200) => Response.json(body, { status, headers: { 'cache-control': 'no-store' } })
const problem = (status, error) => reply({ error }, status)

/** Signs the token with which Apple recognises the app's maker. */
export async function sign(env, issued) {
  const der = Uint8Array.from(atob(env.APNS_KEY.replace(/-----[^-]+-----|\s/g, '')), (c) => c.charCodeAt(0))
  const key = await crypto.subtle.importKey('pkcs8', der, { name: 'ECDSA', namedCurve: 'P-256' }, false, ['sign'])
  const unsigned = [{ alg: 'ES256', kid: env.APNS_KEY_ID }, { iss: env.APNS_TEAM_ID, iat: issued }].map((v) => b64(text(JSON.stringify(v)))).join('.')
  return unsigned + '.' + b64(await crypto.subtle.sign({ name: 'ECDSA', hash: 'SHA-256' }, key, text(unsigned)))
}

export default {
  async fetch(request, env) {
    const { pathname } = new URL(request.url)
    if (pathname === '/healthz') return new Response('ok')
    const relay = () => env.RELAY.get(env.RELAY.idFromName('relay'), { locationHint: 'weur' })
    if (pathname === '/token' && request.method === 'POST') {
      if (!KEY.test(bearer(request))) return problem(401, 'unknown')
      const out = await relay().token(await digest(bearer(request)), await called(request))
      return out.error ? problem(out.status, out.error) : reply(out)
    }
    // A server introduces itself with the code that is part of the app and gets a key of its own.
    if (pathname === '/join' && request.method === 'POST') {
      if (!(await knows(bearer(request), env.JOIN_CODE))) return problem(401, 'refused')
      const secret = 'dgf_' + b64(crypto.getRandomValues(new Uint8Array(32)))
      const error = await relay().join(await called(request), await digest(secret))
      return error ? problem(429, error) : reply({ key: `${secret}@${new URL(request.url).host}` })
    }
    const [, id] = pathname.match(/^\/servers(?:\/(\d+))?$/) ?? [null, null]
    if (id === null) return problem(404, 'not_found')
    if (!(await knows(bearer(request), env.ADMIN_SECRET))) return problem(401, 'refused')
    if (id === undefined && request.method === 'GET') return reply(await relay().list())
    if (id && request.method === 'PUT') {
      const { blocked } = await request.json().catch(() => ({}))
      if (typeof blocked !== 'boolean') return problem(400, 'bad_request')
      await relay().block(Number(id), blocked)
      return new Response(null, { status: 204 })
    }
    if (id && request.method === 'DELETE') {
      await relay().remove(Number(id))
      return new Response(null, { status: 204 })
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
      CREATE TABLE IF NOT EXISTS joins (day INTEGER PRIMARY KEY, used INTEGER NOT NULL);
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

  join(name, hash) {
    const day = Math.floor(now() / 86400)
    const used = this.sql.exec('SELECT used FROM joins WHERE day=?', day).toArray()[0]?.used ?? 0
    if (used >= JOINS_PER_DAY || this.list().length >= MAX_SERVERS) return 'too_many'
    this.sql.exec('DELETE FROM joins WHERE day<?', day)
    this.sql.exec('INSERT OR REPLACE INTO joins VALUES (?,?)', day, used + 1)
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
