import assert from 'node:assert/strict'
import test from 'node:test'
import { SignJWT, generateKeyPair, exportJWK } from 'jose'
import { verify, begin, validate } from './provider.mjs'
import { exercise } from './providers.mjs'
test('scoped subject and connector require current group, issuer, nonce and client', async () => {
  const cfg = {
    issuer: 'http://127.0.0.1:5556',
    clientId: 'console',
    clientSecret: 'fixture',
    connector: 'work',
    people: Object.fromEntries(
      ['alice', 'bob', 'carol'].map(person => [
        person,
        { sub: person, upstream: 'external-' + person },
      ]),
    ),
  }
  assert.throws(() => validate({ ...cfg, issuer: 'https://outside.invalid' }))
  const { publicKey, privateKey } = await generateKeyPair('RS256')
  const keys = { keys: [await exportJWK(publicKey)] }
  const { url, flow } = begin(cfg, 'session', 'draft', Date.now())
  assert.equal(new URL(url).searchParams.get('code_challenge_method'), 'S256')
  const sign = changes =>
    new SignJWT({
      iss: cfg.issuer,
      aud: 'console',
      sub: 'bob',
      groups: ['finance'],
      nonce: flow.nonce,
      federated_claims: { connector_id: 'work', user_id: 'external-bob' },
      ...changes,
    })
      .setProtectedHeader({ alg: 'RS256' })
      .setIssuedAt()
      .setExpirationTime('1m')
      .sign(privateKey)
  await verify(cfg, 'bob', flow.nonce, await sign({}), keys)
  for (const patch of [
    { iss: 'wrong' },
    { nonce: 'old' },
    { groups: ['payments'] },
    { aud: 'another' },
    { sub: 'alice' },
    { federated_claims: { connector_id: 'partner', user_id: 'external-bob' } },
  ]) {
    await assert.rejects(verify(cfg, 'bob', flow.nonce, await sign(patch), keys))
  }
})
test('conditional version race has one winner and the other cannot spend again', async () => {
  const db = new Map()
  await exercise(async (key, value, rows) => {
    if (!rows.length) return db.get(key) ?? ''
    if (db.has(key)) return db.get(key) === value ? 'duplicate' : 'conflict'
    for (const row of rows) db.set(row, value)
    return 'created'
  })
})
