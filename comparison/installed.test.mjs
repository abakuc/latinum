import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createServer } from 'node:http'
import { once } from 'node:events'
import { join } from 'node:path'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { installed } from './installed.mjs'
import { gateway } from './ledger.mjs'

const actor = { scope: 'north/gbp7', person: 'alice' }

test('no package leaves the core available', () => {
  assert.equal(installed('', '/absent'), undefined)
})

test('private installed view checks person, workspace and directory', {
  skip: !process.env.LATINUM_DOMAIN_DIR,
}, async () => {
  const dir = process.env.LATINUM_DOMAIN_DIR
  const view = installed(dir, 'config.yml')
  const text = await view(actor)
  assert.match(text, /deal sample/)
  assert.doesNotMatch(text, /hidden|Bearer/)
  assert.equal(await view({ ...actor, person: 'owner' }), undefined)
  assert.equal(await view({ ...actor, scope: 'south/gbp7' }), undefined)
  assert.equal(await installed(dir, 'README.md')(actor), undefined)
})

test('pairing reads only its session projection and refuses a changed session', async t => {
  const dir = mkdtempSync(join(tmpdir(), 'latinum-'))
  const host = createServer((_, res) => res.end(JSON.stringify({
    scope: actor.scope, domain: 'ignored', history: [],
  })))
  t.after(() => { host.close(); rmSync(dir, { recursive: true, force: true }) })
  host.listen(join(dir, 'ledger.sock'))
  await once(host, 'listening')
  let current = actor
  let expire = false
  const adapter = gateway(dir, id => {
    assert.equal(id, 'allowed')
    return current
  }, () => ({ enabled: true, revision: 1 }), () => {}, async principal => {
    assert.equal(principal, actor)
    if (expire) current = { ...actor, person: 'other' }
    return 'installed'
  })
  assert.equal((await adapter.read('allowed')).domain, undefined)
  const auth = 'Bearer ' + (await adapter.pair('allowed')).code
  assert.equal((await adapter.read(null, auth, true)).domain, 'installed')
  await assert.rejects(adapter.read(null, auth, true))
  expire = true
  await assert.rejects(adapter.read('allowed', undefined, true), /stale/)
})

test('close facts come only from the sender socket, bound to scope, revision and transfer', async t => {
  const dir = mkdtempSync(join(tmpdir(), 'latinum-'))
  const seen = []
  let status = 200
  const facts = { ID: 'one', Seal: 'a'.repeat(64), Journal: true, Definite: true, Absent: true, Codes: ['exceeds_credits'] }
  const host = createServer((req, res) => {
    seen.push([req.method, req.url, req.headers['x-scope'], req.headers['x-revision'], req.headers['x-transfer']])
    res.writeHead(status).end(status === 200 ? JSON.stringify(facts) : '{}')
  })
  t.after(() => { host.close(); rmSync(dir, { recursive: true, force: true }) })
  host.listen(join(dir, 'ledger.sock'))
  await once(host, 'listening')
  const adapter = gateway(dir, () => actor, () => ({ enabled: true, revision: 1 }), () => {})
  assert.deepEqual(await adapter.refusal(actor, 7, 'one'), facts)
  assert.deepEqual(seen[0], ['GET', '/refusal', actor.scope, '7', 'one'])
  status = 409
  assert.equal(await adapter.refusal(actor, 7, 'one'), null)
  host.close()
  assert.equal(await adapter.refusal(actor, 7, 'one'), null)
})
