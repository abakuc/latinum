import { installed } from './installed.mjs'
import { execFile } from 'node:child_process'
import { transfers } from './transfers.mjs'
import { gateway } from './ledger.mjs'
import { openControl, statements } from './control.mjs'
import { createServer } from 'node:http'
import { readFileSync, writeFileSync, renameSync, mkdirSync, statSync, existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { join, resolve } from 'node:path'
import {
  generateRegistrationOptions,
  generateAuthenticationOptions,
  verifyRegistrationResponse,
  verifyAuthenticationResponse,
} from '@simplewebauthn/server'
import { origin, random, digest, begin, finish, validate } from './provider.mjs'
import { initial, change, view, preview, seed, useDirectory } from './domain.mjs'

process.umask(0o077)
const home = resolve(process.argv[2])
mkdirSync(home, { recursive: true, mode: 0o700 })
if (statSync(home).mode & 0o077) throw Error('Use a private directory')
const configPath = join(home, 'work.json')
const config = existsSync(configPath) ? JSON.parse(readFileSync(configPath)) : {}
const anchor = scope => (config[scope] ? digest(JSON.stringify(config[scope])) : null)
const control = await openControl(home)
function check(ok) {
  if (!ok) throw Error('denied')
}
const directoryFile = process.env.LATINUM_CONFIG || fileURLToPath(new URL('../config.yml', import.meta.url))
const directory = seed(directoryFile)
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
// The operator may add currency scopes and chart entries at startup.
function extendsDirectory(old) {
  return old.workspaces.every(w => {
    const next = directory.workspaces.find(row => row.scope === w.scope)
    const roles = members => members.map(({ id, role }) => [id, role])
    return (
      next &&
      !!next.registrar === !!w.registrar &&
      JSON.stringify(roles(w.members)) === JSON.stringify(roles(next.members)) &&
      Object.entries(w.accounts ?? {}).every(([name, kind]) => next.accounts?.[name] === kind)
    )
  })
}
await control.atomic(async tx => {
  const existing = await tx.get('SELECT body FROM directory WHERE id=1')
  const populated = !!(await tx.get('SELECT 1 FROM users LIMIT 1'))
  const pinned = existing?.body ?? (populated ? JSON.stringify(seed('--original')) : encoded)
  const prior = JSON.parse(pinned)
  if (!extendsDirectory(prior))
    throw Error(
      'Team differs from the initial config.yml. Restore the original configuration or run ./latinum with a fresh directory.',
    )
  if (!existing) await tx.run('INSERT INTO directory VALUES(1,?)', encoded)
  else if (pinned !== encoded) await tx.run('UPDATE directory SET body=? WHERE id=1', encoded)
  let additions = scopes
  if (populated || existing) {
    const expected = prior.workspaces
      .flatMap(w => w.members.map(m => identityScope(w.scope) + '/' + m.id))
      .sort()
    const stored = (await tx.all('SELECT name FROM users ORDER BY name')).map(x => x.name)
    check(JSON.stringify(expected) === JSON.stringify(stored))
    additions = scopes.filter(scope => !prior.workspaces.some(w => w.scope === scope))
    if (!additions.length) return
  }
  const file = join(home, 'invitations.json')
  const invitations = existing || populated ? JSON.parse(readFileSync(file, 'utf8')) : {}
  for (const scope of additions)
    for (const { id: person } of members(scope)) {
      const name = identityScope(scope) + '/' + person,
        token = random()
      invitations[name] = token
      await tx.run(
        'INSERT INTO users(name,invitation,expires) VALUES(?,?,?)',
        name,
        digest(token),
        Date.now() + 86400000,
      )
    }
  const temp = file + '.' + random()
  writeFileSync(temp, JSON.stringify(invitations, null, 2), {
    flag: 'wx',
    mode: 0o600,
  })
  renameSync(temp, file)
}, { serializable: true })
useDirectory(directory)
const rpID = 'localhost'
const pending = new Map(),
  sessions = new Map(),
  flows = new Map(),
  tested = new Map()
const nameOf = a => identityScope(a.scope) + '/' + a.person
function user(a, tx = control) {
  return tx.get('SELECT * FROM users WHERE name=?', nameOf(a))
}
async function load(scope, tx = control) {
  const row = await tx.get('SELECT body FROM events WHERE scope=? ORDER BY version DESC LIMIT 1', scope)
  return row ? JSON.parse(row.body) : initial(scope)
}
async function session(sid) {
  const a = sessions.get(sid)
  check(a && a.until > Date.now() && a.generation === (await load(a.scope)).generation)
  return a
}
function connection(a, s) {
  if (!workforce(a.scope).includes(a.person) || !s.enabled || s.active.provider !== 'work') return
  check(s.active.anchor === anchor(s.scope) && a.work === s.active.id && a.workUntil > Date.now())
}
async function current(a, s) {
  s ??= await load(a.scope)
  connection(a, s)
  return view(s, a, Date.now())
}
async function attest(s, cmd) {
  const d = s.draft
  check(d && d.id === cmd.draft)
  for (const person of workforce(s.scope)) {
    const id = { scope: s.scope, person }
    if (d.provider === 'passkey') {
      check((await user(id)).credential)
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
    a = { scope, person: cmd.person, generation: (await load(scope)).generation }
  } else {
    a = await session(sid)
    await current(a)
    if (cmd.action === 'close')
      check(
        Object.keys(cmd).sort().join() === 'action,id,seal' &&
          typeof cmd.id === 'string' &&
          typeof cmd.seal === 'string',
      )
  }
  const row = await user(a)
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
  const row = await user(a)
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
  // Closing a refused release needs host facts from the sender. Read them before
  // the transaction and bind them to the revision they describe.
  let refusal
  if (cmd.action === 'close') {
    const before = await load(a.scope)
    refusal = { revision: before.revision, facts: await ledger.refusal(a, before.revision, cmd.id) }
    check(refusal.facts)
  }
  return control.atomic(async tx => {
    const now = Date.now(),
      s = await load(a.scope, tx)
    check(now < entry.until && a.generation === s.generation)
    if (register) {
      check(
        (await tx.run(
          statements.redeem,
          next.id,
          Buffer.from(next.publicKey).toString('base64url'),
          next.counter,
          row.name,
          row.invitation,
          now,
        )).changes === 1,
      )
      return { registered: true }
    }
    check(
      (await tx.run(statements.counter, next, row.name, row.credential, row.counter)).changes === 1,
    )
    if (auth) {
      const key = random()
      sessions.delete(sid)
      sessions.set(key, { ...a, signed: now, until: now + 900000 })
      res.setHeader('Set-Cookie', 'lab=' + key + '; Path=/; SameSite=Lax; HttpOnly; Max-Age=900')
      return { signed: true }
    }
    check((await session(sid)) === a)
    connection(a, s)
    if (['test', 'activate'].includes(cmd.action) && s.draft?.provider === 'work')
      check(s.draft.anchor === anchor(s.scope))
    if (refusal) check(s.revision === refusal.revision)
    const proof =
      cmd.action === 'test'
        ? { ...(await attest(s, cmd)), anchor: anchor(s.scope) }
        : refusal
          ? { anchor: anchor(s.scope), refusal: refusal.facts }
          : { anchor: anchor(s.scope) }
    const after = change(s, a, cmd, now, proof)
    if (after !== s) await tx.append(s.scope, after.revision, JSON.stringify(after))
    if (after.generation !== s.generation) return { reauthenticate: true }
    return view(after, a, now)
  })
}
const ledger = gateway(home, session, load, connection, installed(process.env.LATINUM_DOMAIN_DIR, directoryFile))
const assets = new Map([
  ['/abakuc.css', 'vendor/design-system/abakuc.css'],
  ['/surface.css', 'vendor/design-system/components/src/surface.css'],
  ['/ui.js', 'vendor/design-system/components/src/ui.js'],
  ['/grid.css', 'vendor/design-system/components/src/grid.css'],
  ['/htmx.js', 'node_modules/htmx.org/dist/htmx.min.js'],
  ['/', 'index.html'],
  ['/app.js', 'app.js'],
  ['/workspace.js', 'workspace.js'],
  ['/gohtmxelm-broker.js', 'vendor/gohtmxelm-broker.js'],
  ['/workspace.css', 'workspace.css'],
  ['/style.css', 'style.css'],
  ['/webauthn.js', 'node_modules/@simplewebauthn/browser/dist/bundle/index.umd.min.js'],
])
const design = JSON.parse(readFileSync(new URL('./vendor/design-system/manifest.json', import.meta.url)))
for (const file of Object.keys(design.files)) {
  if (/^fonts\/[A-Za-z-]+[.][a-f0-9]{64}[.]woff2$/.test(file)) assets.set('/' + file, 'vendor/design-system/' + file)
}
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
    if (req.headers['x-latinum-context']) {
      const a = await session(sid)
      check(req.headers['x-latinum-context'] === a.scope + '|' + a.person + '|' + a.generation)
    }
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
            : path.endsWith('.woff2') ? 'font/woff2' : 'text/javascript',
      )
      return res.end(readFileSync(new URL(assets.get(path), import.meta.url)))
    }
    res.setHeader('Content-Type', 'application/json')
    const send = x => res.end(JSON.stringify(x))
    if (req.method === 'GET' && path === '/updates') {
      check(
        !url.search &&
          req.headers.accept === 'text/event-stream' &&
          (!req.headers.origin || req.headers.origin === origin),
      )
      const actor = await session(sid)
      const state = await load(actor.scope)
      connection(actor, state)
      check(state.enabled)
      let revision = state.revision
      res.writeHead(200, { 'Content-Type': 'text/event-stream', 'X-Accel-Buffering': 'no' })
      res.write('retry: 4000\n\n')
      let ticks = 0
      const timer = setInterval(async () => {
        try {
          check((await session(sid)) === actor)
          const next = await load(actor.scope)
          connection(actor, next)
          check(next.enabled)
          if (revision !== next.revision) {
            revision = next.revision
            res.write('event: invalidate\ndata: {}\n\n')
          } else if (++ticks % 15 === 0) res.write(': keepalive\n\n')
        } catch {
          clearInterval(timer)
          res.end('event: expired\ndata: {}\n\n')
        }
      }, 1000)
      res.on('close', () => clearInterval(timer))
      return
    }
    const fragment = /^\/fragments\/accounts\/([a-z0-9:-]+)$/.exec(path)
    if (req.method === 'GET' && fragment) {
      check(
        !url.search &&
          req.headers['hx-request'] === 'true' &&
          req.headers['x-latinum-context'] &&
          !req.headers.authorization,
      )
      const actor = await session(sid)
      const data = await ledger.read(sid)
      if (
        !data ||
        data.scope !== actor.scope ||
        data.evidence !== req.headers['x-latinum-evidence'] ||
        String(data.revision) !== req.headers['x-latinum-revision']
      )
        return res.writeHead(409).end()
      const account = data.accounts.find(x => x.address === fragment[1])
      if (!account) return res.writeHead(404).end()
      const { currency, scale, asOf, available } = data
      const html = await new Promise(resolve => {
        const renderer = execFile(
          fileURLToPath(new URL('check', import.meta.url)),
          ['--account'],
          { timeout: 1500, maxBuffer: 32768 },
          (error, output) => resolve(error ? null : output),
        )
        renderer.stdin.on('error', () => resolve(null))
        renderer.stdin.end(JSON.stringify({ account, currency, scale, asOf, available }))
      })
      if (!html) return res.writeHead(503).end()
      check((await session(sid)) === actor)
      const state = await load(actor.scope)
      connection(actor, state)
      check(state.enabled && state.revision === data.revision)
      res.setHeader('Content-Type', 'text/html; charset=utf-8')
      res.setHeader('X-Latinum-Evidence', data.evidence)
      return res.end(html)
    }
    if (path === '/reconciliation' && req.method === 'GET') {
      check(!url.search && req.headers.authorization === undefined)
      const a = await session(sid)
      await current(a)
      const checks = (await control.observations(a.scope)).map(r => JSON.parse(r.body))
      return send({ scope: a.scope, checks })
    }
    if (req.method === 'GET' && path === '/ledgers') {
      const a = await session(sid)
      await current(a)
      const [tenant, code] = a.scope.split('/')
      return send({
        ledgers: [
          {
            scope: a.scope,
            tenant,
            currency: code.slice(0, 3).toUpperCase(),
            scale: code.endsWith('7') ? 7 : 2,
          },
        ],
      })
    }
    const report = /^\/(accounts|trial-balance|accounts\/([a-z0-9:-]+)\/statement)$/.exec(path)
    if (req.method === 'GET' && report) {
      check(!url.search && req.headers.authorization === undefined)
      const snapshot = await ledger.read(sid)
      if (!snapshot) return res.writeHead(503).end('{}')
      const {
        scope,
        currency,
        scale,
        revision,
        asOf,
        accounts,
        entries,
        evidence,
        debits,
        credits,
      } = snapshot
      const info = { scope, currency, scale, revision, asOf, evidence }
      if (report[2]) {
        const account = accounts.find(row => row.address === report[2])
        if (!account) return res.writeHead(404).end('{}')
        return send({
          ...info,
          account,
          entries: entries.filter(p => p.debit === account.address || p.credit === account.address),
        })
      }
      return send(
        report[1] === 'accounts' ? { ...info, accounts } : { ...info, accounts, debits, credits },
      )
    }
    const lookup = /^\/transfers(?:\/([a-z0-9-]{1,32})(\/evidence)?)?$/.exec(path)
    if (req.method === 'GET' && lookup) {
      check(!url.search && req.headers.authorization === undefined)
      const snapshot = await ledger.read(sid)
      if (!snapshot) return res.writeHead(503).end('{}')
      const actor = await session(sid)
      const state = await load(actor.scope)
      const rows = transfers({ ...(await current(actor, state)), revision: state.revision }, snapshot)
      if (!rows) return res.writeHead(503).end('{}')
      if (!lookup[1]) return send({ transfers: rows })
      const row = rows.find(t => t.transferId === lookup[1])
      if (!row) return res.writeHead(404).end('{}')
      if (lookup[2]) {
        const item = state.items.find(x => x.id === row.transferId)
        return send({
          transfer: row,
          seal: item.seal,
          approvals: item.votes,
          required: item.required,
          generation: item.generation,
          delivery: snapshot.provider
            ? {
                provider: snapshot.provider,
                receipts:
                  row.postings?.map(p => ({
                    reservation: snapshot.receipts[p.reservationId],
                    settlement: snapshot.receipts[p.settlementId],
                  })) ?? [],
              }
            : null,
          observation: 'unqualified',
          source: 'local-reconciliation',
        })
      }
      return send(row)
    }
    if (req.method === 'GET' && path === '/workspaces')
      return send({
        workspaces: directory.workspaces.map(w => ({
          name: w.name,
          scope: w.scope,
          members: w.members,
          identity: identityScope(w.scope),
          currency: w.scope.split('/')[1].slice(0, 3).toUpperCase(),
          scale: w.scope.endsWith('7') ? 7 : 2,
          work: !!config[w.scope],
        })),
      })
    if (path === '/ledger' && req.method === 'GET') {
      check(!url.search)
      const snapshot = await ledger.read(sid, req.headers.authorization, true)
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
      const a = await session(sid)
      const stateAtCallback = await load(a.scope)
      const target = [stateAtCallback.draft, stateAtCallback.active].find(
        x => x?.id === flow.target,
      )
      check(target && target.anchor === anchor(a.scope))
      await finish(
        config[a.scope],
        a.person,
        flow,
        q.get('code'),
        member(a).role === 'maker' ? target.makers : target.reviewers,
      )
      check((await session(sid)) === a && flow.until > Date.now())
      const s = await load(a.scope)
      check([s.active?.id, s.draft?.id].includes(flow.target))
      tested.set(flow.target + '/' + a.person, Date.now() + 300000)
      a.work = flow.target
      a.workUntil = Date.now() + 300000
      return res.writeHead(303, { Location: '/' }).end()
    }
    if (req.method === 'GET' && path === '/queue') {
      const a = await session(sid),
        s = await load(a.scope)
      const canLink = !!config[a.scope] && workforce(a.scope).includes(a.person)
      const work = canLink && s.draft?.provider === 'work'
      if (
        workforce(a.scope).includes(a.person) &&
        s.active?.provider === 'work' &&
        !(a.work === s.active.id && a.workUntil > Date.now())
      )
        return send({ needsLogin: true, work, scope: a.scope, person: a.person })
      return send({
        ...(await current(a)),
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
    if (path === '/ledgers' || path === '/accounts') {
      check(!url.search && req.headers.authorization === undefined)
      const actor = await session(sid)
      check((await current(actor)).admin && req.headers['x-latinum-context'])
      const result = await ledger.register(sid, path, body)
      if (result?.status === 200) return send(JSON.parse(result.text))
      return res.writeHead([400, 403, 404, 409].includes(result?.status) ? result.status : 503).end('{}')
    }
    if (path === '/reconciliation') {
      check(!url.search && req.headers.authorization === undefined && JSON.stringify(data) === '{}')
      const a = await session(sid),
        state = await load(a.scope)
      await current(a, state)
      const d = await ledger.read(sid)
      check((await session(sid)) === a && (await load(a.scope)).revision === state.revision)
      const record = { id: random(), time: Date.now(), revision: state.revision, status: 'Unknown' }
      if (d && d.scope === a.scope && d.revision === state.revision && d.debits === d.credits) {
        Object.assign(record, {
          status: 'Reconciled',
          digest: d.evidence,
          amount: d.debits,
          asOf: d.asOf,
          accounts: d.accounts.length,
          entries: d.entries.length,
          provider: d.provider,
          receipts: Object.keys(d.receipts ?? {}).length,
        })
      }
      await control.run('INSERT INTO observations(scope,body) VALUES(?,?)', a.scope, JSON.stringify(record))
      return send(record)
    }
    if (path === '/simulate') {
      const actor = await session(sid),
        state = await load(actor.scope)
      await current(actor, state)
      const role = members(actor.scope).find(m => m.id === actor.person)?.role
      check(['admin', 'reviewer'].includes(role) || data.operator === actor.person)
      check(
        typeof data.operator === 'string' &&
          typeof data.amount === 'string' &&
          typeof data.credit === 'string',
      )
      if (data.alwaysDual !== undefined) {
        check(role === 'admin' && state.active && typeof data.alwaysDual === 'boolean')
        state.active = { ...state.active, alwaysDual: data.alwaysDual }
      }
      const id = random().toLowerCase().replaceAll('_', '').slice(0, 24)
      const request = {
        template: 'payment',
        reference: 'simulation-' + id,
        postings: [{ debit: 'escrow', credit: data.credit, amount: data.amount }],
      }
      const { required } = preview(
        state,
        { ...actor, person: data.operator },
        { id, request },
        Date.now(),
      )
      return send({ required })
    }
    if (path === '/transfers/preview' || path === '/transfers') {
      check(
        !url.search &&
          typeof data.transferId === 'string' &&
          data.request &&
          Object.keys(data).every(k => ['transferId', 'request', 'templateRevision', 'previewDigest'].includes(k)),
      )
      const a = await session(sid),
        state = await load(a.scope)
      connection(a, state)
      const cmd = { id: data.transferId, request: data.request }
      if (Object.hasOwn(data, 'templateRevision')) {
        check(Number.isSafeInteger(data.templateRevision) && data.templateRevision > 0)
        cmd.templateRevision = data.templateRevision
      }
      if (path === '/transfers/preview') return send(preview(state, a, cmd, Date.now()))
      check(typeof data.previewDigest === 'string')
      return send(
        await options(sid, { ...cmd, action: 'submit', previewDigest: data.previewDigest }),
      )
    }
    if (path === '/pair') {
      check(JSON.stringify(data) === '{}')
      return send(await ledger.pair(sid))
    }
    if (path === '/logout') {
      sessions.delete(sid)
      return send({})
    }
    if (path === '/begin') return send(await options(sid, data))
    if (path === '/finish') return send(await complete(sid, data, res))
    check(path === '/connect')
    const a = await session(sid),
      s = await load(a.scope),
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
