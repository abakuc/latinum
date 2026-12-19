import { transfers } from './transfers.mjs'
import { gateway } from './ledger.mjs'
import { DatabaseSync } from 'node:sqlite'
import { createServer } from 'node:http'
import { readFileSync, writeFileSync, mkdirSync, statSync, existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { join, resolve } from 'node:path'
import {
  generateRegistrationOptions,
  generateAuthenticationOptions,
  verifyRegistrationResponse,
  verifyAuthenticationResponse,
} from '@simplewebauthn/server'
import { origin, random, digest, begin, finish, validate } from './provider.mjs'
import { initial, change, view, seed, useDirectory } from './domain.mjs'

process.umask(0o077)
const home = resolve(process.argv[2])
mkdirSync(home, { recursive: true, mode: 0o700 })
if (statSync(home).mode & 0o077) throw Error('Use a private directory')
const configPath = join(home, 'work.json')
const config = existsSync(configPath) ? JSON.parse(readFileSync(configPath)) : {}
const anchor = scope => (config[scope] ? digest(JSON.stringify(config[scope])) : null)
const database = new DatabaseSync(join(home, 'queue.db'))
database.exec(`
 PRAGMA busy_timeout=5000;
 PRAGMA journal_mode=WAL;
 PRAGMA synchronous=FULL;
 CREATE TABLE IF NOT EXISTS events(scope TEXT,version INTEGER,body TEXT NOT NULL,PRIMARY KEY(scope,version));
 CREATE TABLE IF NOT EXISTS directory(id INTEGER PRIMARY KEY CHECK(id=1), body TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS users(name TEXT PRIMARY KEY,invitation TEXT,expires INTEGER,credential TEXT UNIQUE,key TEXT,counter INTEGER);
`)
const run = (sql, ...values) => database.prepare(sql).run(...values)
const get = (sql, ...values) => database.prepare(sql).get(...values)
function check(ok) {
  if (!ok) throw Error('denied')
}
function atomic(fn) {
  database.exec('BEGIN IMMEDIATE')
  try {
    const result = fn()
    database.exec('COMMIT')
    return result
  } catch (error) {
    database.exec('ROLLBACK')
    throw error
  }
}
const directory = seed(
  process.env.LATINUM_CONFIG || fileURLToPath(new URL('../config.yml', import.meta.url)),
)
// Legacy invitation keys carried only the tenant. New keys bind the full ledger.
const identityScope = scope => scope.replace(/\/gbp$/, '')
const scopes = directory.workspaces.map(w => w.scope)
const members = scope => directory.workspaces.find(w => w.scope === scope)?.members ?? []
const member = a => members(a.scope).find(m => m.id === a.person)
const workforce = scope =>
  members(scope)
    .filter(m => m.role !== 'admin')
    .map(m => m.id)
for (const [scope, entry] of Object.entries(config)) {
  check(scopes.includes(scope))
  validate(entry, workforce(scope))
}
const encoded = JSON.stringify(directory)
// Only organisation and member display names may change across restarts.
function assignments(body) {
  const saved = JSON.parse(body)
  for (const w of saved.workspaces) {
    delete w.name
    for (const m of w.members) delete m.name
  }
  return JSON.stringify(saved)
}
atomic(() => {
  const existing = get('SELECT body FROM directory WHERE id=1')
  const populated = !!get('SELECT 1 FROM users LIMIT 1')
  const pinned = existing?.body ?? (populated ? JSON.stringify(seed('--original')) : encoded)
  if (assignments(pinned) !== assignments(encoded))
    throw Error(
      'Team differs from the initial config.yml. Restore the original configuration or run ./latinum with a fresh directory.',
    )
  if (!existing) run('INSERT INTO directory VALUES(1,?)', encoded)
  else if (pinned !== encoded) run('UPDATE directory SET body=? WHERE id=1', encoded)
  if (populated || existing) {
    const expected = directory.workspaces
      .flatMap(w => w.members.map(m => identityScope(w.scope) + '/' + m.id))
      .sort()
    const stored = database
      .prepare('SELECT name FROM users ORDER BY name')
      .all()
      .map(x => x.name)
    check(JSON.stringify(expected) === JSON.stringify(stored))
    return
  }
  const invitations = {}
  for (const scope of scopes)
    for (const { id: person } of members(scope)) {
      const name = identityScope(scope) + '/' + person,
        token = random()
      invitations[name] = token
      run(
        'INSERT INTO users(name,invitation,expires) VALUES(?,?,?)',
        name,
        digest(token),
        Date.now() + 86400000,
      )
    }
  writeFileSync(join(home, 'invitations.json'), JSON.stringify(invitations, null, 2), {
    flag: 'wx',
    mode: 0o600,
  })
})
useDirectory(directory)
const rpID = 'localhost'
const pending = new Map(),
  sessions = new Map(),
  flows = new Map(),
  tested = new Map()
const nameOf = a => identityScope(a.scope) + '/' + a.person
function user(a) {
  return get('SELECT * FROM users WHERE name=?', nameOf(a))
}
function load(scope) {
  const row = get('SELECT body FROM events WHERE scope=? ORDER BY version DESC LIMIT 1', scope)
  return row ? JSON.parse(row.body) : initial(scope)
}
function session(sid) {
  const a = sessions.get(sid)
  check(a && a.until > Date.now() && a.generation === load(a.scope).generation)
  return a
}
function connection(a, s) {
  if (!workforce(a.scope).includes(a.person) || !s.enabled || s.active.provider !== 'work') return
  check(s.active.anchor === anchor(s.scope) && a.work === s.active.id && a.workUntil > Date.now())
}
function current(a, s = load(a.scope)) {
  connection(a, s)
  return view(s, a, Date.now())
}
function attest(s, cmd) {
  const d = s.draft
  check(d && d.id === cmd.draft)
  for (const person of workforce(s.scope)) {
    const id = { scope: s.scope, person }
    if (d.provider === 'passkey') {
      check(user(id).credential)
      check(
        [...sessions.values()].some(
          a =>
            a.scope === s.scope &&
            a.person === person &&
            a.generation === s.generation &&
            a.until > Date.now() &&
            a.signed + 300000 > Date.now(),
        ),
      )
    } else check(tested.get(d.id + '/' + person) > Date.now())
  }
  return { provider: d.provider, draft: d.id, people: workforce(s.scope) }
}
async function options(sid, cmd) {
  check(cmd && typeof cmd.action === 'string')
  const register = cmd.action === 'register',
    auth = register || cmd.action === 'login'
  let a
  if (auth) {
    check(typeof cmd.tenant === 'string' && typeof cmd.person === 'string')
    const scope = scopes.find(value => identityScope(value) === cmd.tenant)
    check(scopes.includes(scope) && members(scope).some(m => m.id === cmd.person))
    a = { scope, person: cmd.person, generation: load(scope).generation }
  } else {
    a = session(sid)
    current(a)
  }
  const row = user(a)
  let opts
  if (register) {
    check(row.invitation && row.expires > Date.now() && digest(cmd.token) === row.invitation)
    opts = await generateRegistrationOptions({
      rpName: 'Latinum lab',
      rpID,
      userName: row.name,
      userID: Buffer.from(digest(row.name)),
      attestationType: 'none',
      authenticatorSelection: { residentKey: 'preferred', userVerification: 'required' },
    })
    delete cmd.token
  } else {
    check(row.credential)
    opts = await generateAuthenticationOptions({
      rpID,
      userVerification: 'required',
      allowCredentials: [{ id: row.credential }],
    })
  }
  const ticket = random()
  check(pending.size < 512)
  pending.set(ticket, {
    a,
    sid,
    auth,
    register,
    cmd,
    challenge: opts.challenge,
    until: Date.now() + 60000,
  })
  return { ticket, options: opts }
}
async function complete(sid, packet, res) {
  const entry = pending.get(packet.ticket)
  pending.delete(packet.ticket)
  check(
    entry &&
      entry.sid === sid &&
      entry.until > Date.now() &&
      Object.keys(packet).sort().join(',') === 'credential,ticket',
  )
  const { a, auth, register, cmd, challenge } = entry
  const row = user(a)
  const args = {
    response: packet.credential,
    expectedChallenge: challenge,
    expectedOrigin: origin,
    expectedRPID: rpID,
    requireUserVerification: true,
  }
  let next
  if (register) {
    const r = await verifyRegistrationResponse(args)
    check(r.verified && r.registrationInfo.userVerified)
    next = r.registrationInfo.credential
  } else {
    check(packet.credential.id === row.credential)
    const r = await verifyAuthenticationResponse({
      ...args,
      credential: {
        id: row.credential,
        publicKey: Buffer.from(row.key, 'base64url'),
        counter: row.counter,
      },
    })
    check(r.verified && r.authenticationInfo.userVerified)
    next = r.authenticationInfo.newCounter
  }
  return atomic(() => {
    const now = Date.now(),
      s = load(a.scope)
    check(now < entry.until && a.generation === s.generation)
    if (register) {
      check(
        run(
          'UPDATE users SET invitation=NULL,credential=?,key=?,counter=? WHERE name=? AND invitation=? AND expires>?',
          next.id,
          Buffer.from(next.publicKey).toString('base64url'),
          next.counter,
          row.name,
          row.invitation,
          now,
        ).changes === 1,
      )
      return { registered: true }
    }
    check(
      run(
        'UPDATE users SET counter=? WHERE name=? AND credential=? AND counter=?',
        next,
        row.name,
        row.credential,
        row.counter,
      ).changes === 1,
    )
    if (auth) {
      const key = random()
      sessions.delete(sid)
      sessions.set(key, { ...a, signed: now, until: now + 900000 })
      res.setHeader('Set-Cookie', 'lab=' + key + '; Path=/; SameSite=Lax; HttpOnly; Max-Age=900')
      return { signed: true }
    }
    check(session(sid) === a)
    connection(a, s)
    if (['test', 'activate'].includes(cmd.action) && s.draft?.provider === 'work')
      check(s.draft.anchor === anchor(s.scope))
    const proof =
      cmd.action === 'test'
        ? { ...attest(s, cmd), anchor: anchor(s.scope) }
        : { anchor: anchor(s.scope) }
    const after = change(s, a, cmd, now, proof)
    if (after !== s)
      run('INSERT INTO events VALUES(?,?,?)', s.scope, after.revision, JSON.stringify(after))
    if (after.generation !== s.generation) return { reauthenticate: true }
    return view(after, a, now)
  })
}
const ledger = gateway(home, session, load, connection)
const assets = new Map([
  ['/', 'index.html'],
  ['/app.js', 'app.js'],
  ['/style.css', 'style.css'],
  ['/webauthn.js', 'node_modules/@simplewebauthn/browser/dist/bundle/index.umd.min.js'],
])
createServer(async (req, res) => {
  try {
    res.setHeader('Cache-Control', 'no-store')
    res.setHeader(
      'Content-Security-Policy',
      "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'",
    )
    res.setHeader('Referrer-Policy', 'no-referrer')
    res.setHeader('X-Content-Type-Options', 'nosniff')
    check('http://' + req.headers.host === origin)
    const sid = /(?:^|; )lab=([\w-]+)/.exec(req.headers.cookie ?? '')?.[1]
    const url = new URL(req.url, origin)
    check(url.origin === origin)
    const path = url.pathname
    if (req.method === 'GET' && assets.has(path)) {
      res.setHeader(
        'Content-Type',
        path === '/'
          ? 'text/html; charset=utf-8'
          : path.endsWith('.css')
            ? 'text/css'
            : 'text/javascript',
      )
      return res.end(readFileSync(new URL(assets.get(path), import.meta.url)))
    }
    res.setHeader('Content-Type', 'application/json')
    const send = x => res.end(JSON.stringify(x))
    const lookup = /^\/transfers(?:\/([a-z0-9-]{1,32}))?$/.exec(path)
    if (req.method === 'GET' && lookup) {
      check(!url.search && req.headers.authorization === undefined)
      const snapshot = await ledger.read(sid)
      if (!snapshot) return res.writeHead(503).end('{}')
      const actor = session(sid)
      const state = load(actor.scope)
      const rows = transfers({ ...current(actor, state), revision: state.revision }, snapshot)
      if (!rows) return res.writeHead(503).end('{}')
      if (!lookup[1]) return send({ transfers: rows })
      const row = rows.find(t => t.transferId === lookup[1])
      if (!row) return res.writeHead(404).end('{}')
      return send(row)
    }
    if (req.method === 'GET' && path === '/workspaces')
      return send({ workspaces: directory.workspaces.map(w => ({ ...w, identity: identityScope(w.scope), currency: w.scope.split('/')[1].slice(0,3).toUpperCase(), scale: w.scope.endsWith('7') ? 7 : 2, work: !!config[w.scope] })) })
    if (path === '/ledger' && req.method === 'GET') {
      check(!url.search)
      const snapshot = await ledger.read(sid, req.headers.authorization)
      if (!snapshot) return res.writeHead(503).end('{}')
      const organisation = directory.workspaces.find(w => w.scope === snapshot.scope).name
      return send({ ...snapshot, organisation })
    }
    for (const map of [sessions, pending, flows])
      for (const [k, x] of map) if (x.until <= Date.now()) map.delete(k)
    if (req.method === 'GET' && path === '/callback') {
      const q = url.searchParams,
        state = q.get('state'),
        flow = flows.get(state)
      flows.delete(state)
      check(
        flow &&
          flow.session === sid &&
          q.getAll('state').length === 1 &&
          q.getAll('code').length === 1 &&
          q.get('code') &&
          !q.has('error'),
      )
      const a = session(sid)
      const stateAtCallback = load(a.scope)
      const target = [stateAtCallback.draft, stateAtCallback.active].find(x => x?.id === flow.target)
      check(target && target.anchor === anchor(a.scope))
      await finish(
        config[a.scope],
        a.person,
        flow,
        q.get('code'),
        member(a).role === 'maker' ? target.makers : target.reviewers,
      )
      check(session(sid) === a && flow.until > Date.now())
      const s = load(a.scope)
      check([s.active?.id, s.draft?.id].includes(flow.target))
      tested.set(flow.target + '/' + a.person, Date.now() + 300000)
      a.work = flow.target
      a.workUntil = Date.now() + 300000
      return res.writeHead(303, { Location: '/' }).end()
    }
    if (req.method === 'GET' && path === '/queue') {
      const a = session(sid),
        s = load(a.scope)
      const canLink = !!config[a.scope] && workforce(a.scope).includes(a.person)
      const work = canLink && s.draft?.provider === 'work'
      if (
        workforce(a.scope).includes(a.person) &&
        s.active?.provider === 'work' &&
        !(a.work === s.active.id && a.workUntil > Date.now())
      )
        return send({ needsLogin: true, work, scope: a.scope, person: a.person })
      return send({
        ...current(a),
        work,
        revision: s.revision,
        connected: process.argv.includes('--connected'),
      })
    }
    check(
      req.method === 'POST' &&
        req.headers.origin === origin &&
        req.headers['content-type'] === 'application/json',
    )
    let body = ''
    for await (const part of req) {
      body += part
      check(body.length <= 32768)
    }
    const data = JSON.parse(body)
    if (path === '/pair') {
      check(JSON.stringify(data) === '{}')
      return send(ledger.pair(sid))
    }
    if (path === '/logout') {
      sessions.delete(sid)
      return send({})
    }
    if (path === '/begin') return send(await options(sid, data))
    if (path === '/finish') return send(await complete(sid, data, res))
    check(path === '/connect')
    const a = session(sid),
      s = load(a.scope),
      target = data.draft ? s.draft : s.active
    check(target?.provider === 'work' && workforce(a.scope).includes(a.person))
    check(target.anchor === anchor(a.scope))
    const request = begin(config[a.scope], sid, target.id, Date.now())
    flows.set(request.state, request.flow)
    send({ url: request.url })
  } catch {
    res.writeHead(403).end('{}')
  }
}).listen(8791, '127.0.0.1', () => console.log(origin))
