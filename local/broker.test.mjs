import { test } from 'node:test'
import assert from 'node:assert/strict'
import { generateKeyPair, SignJWT, exportJWK, createLocalJWKSet } from 'jose'
import { identity, callback, expectOrigin, registration } from './login.mjs'

const issuer = 'http://127.0.0.1:5556'
const { privateKey, publicKey } = await generateKeyPair('RS256')
const key = createLocalJWKSet({ keys: [{ ...(await exportJWK(publicKey)), kid: 'test' }] })
const now = Math.floor(Date.now() / 1000)
const claims = {
  iss: issuer,
  aud: 'latinum',
  iat: now,
  exp: now + 60,
  nonce: 'original',
  sub: registration.maker.sub,
  federated_claims: { connector_id: 'work', user_id: registration.maker.upstream },
}
const sign = body =>
  new SignJWT(body).setProtectedHeader({ alg: 'RS256', kid: 'test' }).sign(privateKey)
test('verified subject maps to a single enrolled person', async () => {
  const token = await sign(claims)
  assert.equal((await identity(token, key, 'original')).sub, claims.sub)
  await assert.rejects(identity(token, key, 'other'))
  await assert.rejects(identity(token.slice(0, -8) + 'aaaaaaaa', key, 'original'))
  for (const patch of [
    { aud: 'other' },
    { aud: ['latinum', 'other'] },
    { iss: issuer + '/' },
    { azp: 'other' },
    { exp: now - 1 },
    { iat: now + 180 },
    { sub: 'unknown' },
    { federated_claims: { connector_id: 'other', user_id: registration.maker.upstream } },
    { federated_claims: { connector_id: 'work', user_id: registration.checker.upstream } },
  ]) {
    const token = await sign({ ...claims, ...patch })
    await assert.rejects(identity(token, key, 'original'))
  }
})
test('consume state even when callback validation fails', () => {
  const request = () => ({ state: 'fresh', used: false })
  const url = 'http://127.0.0.1:8890/callback?state=fresh&code=code'
  const good = request()
  assert.equal(callback(good, new URL(url)), 'code')
  assert.throws(() => callback(good, new URL(url)))
  for (const bad of [
    url.replace('fresh', 'other'),
    url + '&state=fresh',
    url + '&code=other',
    url + '&error=login_required',
    url.replace('8890', '8891'),
    url + '#fragment',
  ]) {
    const flow = request()
    assert.throws(() => callback(flow, new URL(bad)))
    assert.throws(() => callback(flow, new URL(url)))
  }
})
test('browser refuses untrusted redirects before any connection', () => {
  for (const value of [
    'http://example.invalid',
    'http://localhost:5556',
    'http://127.0.0.1:8888',
    'http://user@127.0.0.1:5556',
    'https://127.0.0.1:5557',
  ]) {
    assert.throws(() => expectOrigin(new URL(value)))
  }
})
import { approve } from './approval.mjs'
const session = async name => ({
  verified: true,
  tenant: 'synthetic',
  generation: 1,
  issuer,
  connector: 'work',
  sub: registration[name].sub,
  groups: registration[name].groups,
  expires: now + 60,
})
function memory() {
  const db = new Map()
  return {
    db,
    commit: async (key, value, rows) => {
      if (!rows.length) return db.get(key) ?? ''
      if (db.has(key)) return db.get(key) === value ? 'duplicate' : 'conflict'
      for (const row of rows) db.set(row, value)
      return 'created'
    },
  }
}
test('missing audit and same person stop dispatch', async () => {
  for (const mode of ['missing', 'same', 'accepted']) {
    const { db, commit } = memory()
    const run = () =>
      approve(
        async (k, v, rows) => {
          if (k === 'audit-proposal' && mode === 'missing') return ''
          return commit(k, v, rows)
        },
        mode === 'same' ? () => session('maker') : session,
      )
    if (mode === 'accepted') {
      await run()
      assert.equal(db.get('charge'), db.get('dispatch'))
      assert.match(db.get('dispatch'), /checker\|release$/)
    } else {
      await assert.rejects(run())
      assert(!db.has('dispatch'))
    }
  }
})
