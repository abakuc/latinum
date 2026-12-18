// Exercise the same queue transitions over conditional provider transactions.
// This storage comparison uses synthetic ceremony inputs, never real credentials.
import { initial, change } from './domain.mjs'
import assert from 'node:assert/strict'
export async function exercise(commit) {
  const read = k => commit(k, '', [])
  const key = (scope, n) => 'enterprise-' + scope.split('/')[0] + '-' + n
  async function persist(s, person, action, data = {}, time = 100) {
    const proposal = { action, ...data }
    const proof = { draft: data.draft, provider: 'passkey', people: ['alice', 'bob', 'carol'] }
    const next = change(
      s,
      { scope: s.scope, generation: s.generation, person },
      proposal,
      time,
      proof,
    )
    const version = key(s.scope, next.revision)
    const text = JSON.stringify(next)
    const result = await commit(version, text, [version, 'audit-' + version])
    if (result === 'conflict') return null
    assert.equal(result, 'created')
    assert.equal(await read(version), text)
    assert.equal(await read('audit-' + version), text)
    return next
  }
  for (const scope of ['north/gbp', 'south/gbp']) {
    let s = initial(scope)
    s = await persist(s, 'owner', 'draft', {
      provider: 'passkey',
      makers: 'operations',
      reviewers: 'treasury',
    })
    s = await persist(s, 'owner', 'test', { draft: s.draft.id })
    s = await persist(s, 'deputy', 'activate', { draft: s.draft.id })
    for (const id of ['one', 'two'])
      s = await persist(s, 'alice', 'submit', { id, payee: 'supplier', amount: '6000' })
    s = JSON.parse(await read(key(scope, s.revision)))
    assert.equal(s.notices.length, 4)
    const commands = s.items.map(({ id, seal }) => ({ id, seal }))
    for (const cmd of commands) s = await persist(s, 'bob', 'approve', cmd)
    const results = await Promise.all(commands.map(cmd => persist(s, 'carol', 'approve', cmd)))
    assert.equal(results.filter(Boolean).length, 1)
    s = JSON.parse(await read(key(scope, s.revision + 1)))
    assert.equal(s.scope, scope)
    assert.equal(s.outbox.length, 1)
    assert.equal(s.charges.length, 1)
    assert.equal(s.charges[0].amount, 6000)
    assert.equal(s.charges[0].id, s.outbox[0].id)
    await assert.rejects(
      persist(
        s,
        'carol',
        'approve',
        commands.find(x => x.id !== s.charges[0].id),
      ),
      /refused/,
    )
    assert.equal(await read(key(scope, s.revision + 1)), '')
    console.log('tenant comparison', scope, 'one conditional winner, retry refused, 6000 charged')
  }
}
