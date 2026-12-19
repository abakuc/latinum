import test from 'node:test'
import assert from 'node:assert/strict'
import { initial, change, view, day } from './compare.mjs'

const now = 1728000000000
function scenario() {
  let state = initial('north/gbp'),
    time = now
  const use = (person, action, data = {}) => {
    state = change(
      state,
      { scope: 'north/gbp', person, generation: state.generation },
      { action, ...data },
      time,
      { draft: data.draft, provider: 'passkey', people: ['alice', 'bob', 'carol'] },
    )
  }
  const configure = () => {
    use('owner', 'draft', { provider: 'passkey', makers: 'operations', reviewers: 'treasury' })
    use('owner', 'test', { draft: state.draft.id })
    use('deputy', 'activate', { draft: state.draft.id })
  }
  const submit = (id, amount) => use('alice', 'submit', { id, amount, payee: 'supplier' })
  const vote = (person, id, action = 'approve') =>
    use(person, action, { id, seal: state.items.find(x => x.id === id).seal })
  return { use, configure, submit, vote, read: () => state, tick: offset => (time = now + offset) }
}
test('replacements invalidate the test, owner cannot self-activate, recovery stays possible', () => {
  const { use, read, configure } = scenario()
  const d = { provider: 'passkey', makers: 'operations', reviewers: 'treasury' }
  assert.throws(() => use('alice', 'draft', d), /^Error: refused$/)
  assert.throws(() => use('owner', 'draft', { ...d, provider: 'https://outside.invalid' }), /^Error: refused$/)
  assert.throws(() => use('owner', 'draft', { ...d, reviewers: 'operations' }), /^Error: refused$/)
  use('owner', 'draft', d)
  const draft = read().draft.id
  assert.throws(() => use('deputy', 'activate', { draft }), /^Error: refused$/)
  use('owner', 'test', { draft })
  assert.throws(() => use('owner', 'activate', { draft }), /^Error: refused$/)
  use('owner', 'draft', d)
  assert.throws(() => use('deputy', 'activate', { draft }), /^Error: refused$/)
  configure()
  assert(read().enabled)
})
test('stale session, tenant spoof, cross-recipient read and changed retries fail', () => {
  const { configure, submit, read, use, vote } = scenario()
  configure()
  submit('one', '2500')
  const s = read(),
    actor = { scope: s.scope, generation: s.generation, person: 'bob' }
  assert.equal(view(s, actor, now).notices.length, 1)
  for (const patch of [{ scope: 'south/gbp' }, { generation: 0 }, { person: 'anonymous' }])
    assert.throws(() => view(s, { ...actor, ...patch }, now), /^Error: refused$/)
  assert.throws(() => use('alice', 'read', { id: 'one' }), /^Error: refused$/)
  use('bob', 'read', { id: 'one' })
  use('bob', 'read', { id: 'one' })
  assert(!read().notices.find(n => n.to === 'carol').read)
  assert.throws(() => submit('one', '3000'), /^Error: refused$/)
  submit('one', '2500')
  assert.equal(read().items.length, 1)
  assert.throws(() => vote('alice', 'one'), /^Error: refused$/)
  assert.throws(() => use('bob', 'approve', { id: 'one', seal: 'wrong' }), /^Error: refused$/)
  vote('bob', 'one')
  assert.throws(() => vote('carol', 'one'), /^Error: refused$/)
  assert.equal(read().outbox.length, 1)
})
test('rolling limit survives split requests and drops the exact lower boundary', () => {
  const { configure, submit, vote, read, tick } = scenario()
  configure()
  submit('one', '4000')
  vote('bob', 'one')
  submit('two', '6000')
  vote('carol', 'two')
  assert.equal(read().charges.length, 1)
  vote('bob', 'two')
  tick(day - 1)
  assert.throws(() => submit('three', '1'), /^Error: refused$/)
  tick(day)
  submit('three', '1')
  vote('bob', 'three')
  assert.equal(read().charges.length, 3)
  tick(day - 1)
  assert.throws(() => submit('four', '20'), /^Error: refused$/)
})
test('pre-existing small payment must not bypass higher tier after previous release', () => {
  const { configure, submit, vote, read } = scenario()
  configure()
  submit('one', '3000')
  submit('two', '3000')
  vote('bob', 'one')
  assert.throws(() => vote('carol', 'two'), /^Error: refused$/)
  assert.equal(read().outbox.length, 1)
})
test('generation change invalidates partial votes, termination and expiry are final', () => {
  const { configure, submit, vote, read, tick } = scenario()
  configure()
  submit('one', '6000')
  vote('bob', 'one')
  assert.throws(() => vote('bob', 'one'), /^Error: refused$/)
  configure()
  assert.throws(() => vote('carol', 'one'), /^Error: refused$/)
  submit('two', '200')
  vote('bob', 'two', 'reject')
  submit('three', '200')
  vote('alice', 'three', 'cancel')
  submit('four', '200')
  tick(read().items.at(-1).expires - now)
  for (const id of ['two', 'three', 'four']) assert.throws(() => vote('carol', id), /^Error: refused$/)
  assert.equal(read().charges.length, 0)
})
