import { test } from 'node:test'
import assert from 'node:assert/strict'
import { resolve, Request, permitted, route } from './fixture.mjs'

function directory() {
  const users = [
    ['m', 'maker', ['create', 'review']],
    ['a', 'anna', ['review']],
    ['b', 'ben', ['review']],
    ['bot', 'svc', ['review']],
    ['o', 'owner', ['admin']],
  ]
  const links = users.map(([sub, person]) => ({ sub, person, connector: 'work' }))
  links.push({ sub: 'other', person: 'maker', connector: 'partner' })
  const members = users.map(([, person, grants]) => ({
    person,
    grants,
    human: person !== 'svc',
    active: true,
    tenant: 't',
    ledger: 'l',
  }))
  function claim(sub) {
    return {
      verified: true,
      issuer: 'https://broker.invalid',
      tenant: 't',
      generation: 3,
      connector: sub === 'other' ? 'partner' : 'work',
      sub,
      expires: 80,
      groups: ['finance', 'payments', 'owners'],
      email: 'same@example.invalid',
    }
  }
  return {
    now: 5,
    tenant: 't',
    ledger: 'l',
    issuer: 'https://broker.invalid',
    generation: 3,
    policy: 7,
    spent: 0n,
    limit: 50000n,
    links,
    members,
    claim,
    mappings: [
      { connector: 'work', group: 'finance', role: 'review' },
      { connector: 'work', group: 'payments', role: 'create' },
      { connector: 'partner', group: 'finance', role: 'review' },
    ],
  }
}
const payment = {
  key: 'op',
  transfer: '42',
  asset: 'GBP',
  from: 'debit',
  to: 'credit',
  amount: '1000',
  fee: '0',
  established: true,
  exemption: true,
  deadline: 60,
}
function setup(change = {}) {
  const d = directory()
  const req = new Request(d, d.claim('m'), { ...payment, ...change })
  const vote = (sub, action = 'approve') => req.vote(req.challenge(d.claim(sub), action, true))
  return { d, req, vote }
}

test('fail closed on Cedar diagnostics, exceptions and missing decisions', () => {
  assert(
    !permitted({
      type: 'success',
      response: { decision: 'allow', diagnostics: { errors: ['bad'] } },
    }),
  )
  for (const invalid of [undefined, {}, { type: 'failure' }]) assert(!permitted(invalid))
})
test('map by connector, issuer, generation and subject, never email', () => {
  const d = directory()
  assert.equal(resolve(d, d.claim('a')).person, 'anna')
  assert.equal(resolve(d, d.claim('b')).person, 'ben')
  assert.equal(resolve(d, d.claim('other')).person, 'maker')
  for (const patch of [
    { verified: false },
    { issuer: 'wrong' },
    { sub: 'missing' },
    { tenant: 'x' },
    { generation: 2 },
    { expires: 5 },
    { connector: 'partner' },
    { groups: null },
  ])
    assert.throws(() => resolve(d, { ...d.claim('a'), ...patch }))
  d.links.push({ ...d.links[1], person: 'ben' })
  assert.throws(() => resolve(d, d.claim('a')))
})
test('source groups cannot grant privileges beyond the ledger membership', () => {
  for (const patch of [
    { ledger: 'x' },
    { tenant: 'x' },
    { active: false },
    { grants: ['admin'] },
  ]) {
    const { d, vote } = setup()
    Object.assign(d.members[1], patch)
    assert.throws(() => vote('a'))
  }
  const { d, vote } = setup()
  d.mappings = d.mappings.filter(x => x.group !== 'finance')
  assert.throws(() => vote('a'))
  assert.throws(() => new Request(d, d.claim('a'), payment))
})
test('a second login, owner, service or missing step-up cannot act as checker', () => {
  const { d, req, vote } = setup()
  for (const sub of ['m', 'other', 'o', 'bot'])
    for (const action of ['approve', 'reject']) assert.throws(() => vote(sub, action))
  assert.throws(() => req.challenge(d.claim('a'), 'approve', false))
  assert.throws(() => req.release())
})
test('routing uses total debit and cumulative exposure including fees', () => {
  for (const [amount, required] of [
    ['1', 0],
    ['999', 0],
    ['1000', 1],
    ['9999', 1],
    ['10000', 2],
    ['50000', 2],
  ])
    assert.equal(route({ ...payment, amount }, 0n), required)
  assert.equal(setup({ amount: '999', exemption: false }).req.required, 1)
  assert.equal(setup({ amount: '999', established: false }).req.required, 1)
  assert.equal(setup({ amount: '999', fee: '1' }).req.required, 1)
  assert.equal(route({ ...payment, amount: '500' }, 500n), 1)
  for (const amount of ['0', '-1', '010', '1.5', '50001', '1e3', 999])
    assert.throws(() => setup({ amount }))
  assert.throws(() => setup({ asset: 'USD' }))
})
test('direct, four eyes and two independent reviewers release exactly once', () => {
  for (const [amount, n] of [
    ['999', 0],
    ['1000', 1],
    ['10000', 2],
  ]) {
    const { d, req, vote } = setup({ amount })
    for (const sub of ['a', 'b'].slice(0, n)) {
      assert.throws(() => req.release())
      vote(sub)
      assert.throws(() => vote(sub))
    }
    assert.equal(req.release().transfer, '42')
    assert.throws(() => req.release())
    assert.throws(() => req.cancel(d.claim('m')))
    assert.equal(d.spent, BigInt(amount))
    assert.equal(req.audit.filter(e => e.action === 'release').length, 1)
  }
})
test('challenge is single-use, scoped to a request, and short-lived', () => {
  const { d, req } = setup()
  const proof = req.challenge(d.claim('a'), 'approve', true)
  assert.throws(() => setup().req.vote(proof))
  assert.throws(() => req.vote({ ...proof, action: 'reject' }))
  req.vote(proof)
  assert.throws(() => req.vote(proof))
  const stale = setup()
  const old = stale.req.challenge(stale.d.claim('a'), 'approve', true)
  stale.d.now += 6
  assert.throws(() => stale.req.vote(old))
})
test('reject and cancellation are terminal, even with an outstanding challenge', () => {
  for (const action of ['reject', 'cancel']) {
    const { d, req, vote } = setup()
    const proof = req.challenge(d.claim('b'), 'approve', true)
    if (action === 'reject') vote('a', 'reject')
    else req.cancel(d.claim('m'))
    assert.throws(() => req.vote(proof))
    assert.throws(() => req.release())
  }
})
test('release checks authority again, including the maker, deadline and budget', () => {
  for (const change of [
    d => d.policy++,
    d => d.generation++,
    d => (d.now = 60),
    d => (d.spent = 49999n),
    d => (d.members[0].active = false),
    d => (d.members[1].grants = []),
    d => (d.mappings = []),
  ]) {
    const { d, req, vote } = setup()
    vote('a')
    change(d)
    assert.throws(() => req.release())
  }
})
test('instructions are sealed at proposal and stale direct decisions cannot split limits', () => {
  const d = directory()
  const original = { ...payment, amount: '600' }
  const first = new Request(d, d.claim('m'), original)
  const second = new Request(d, d.claim('m'), { ...original, key: 'two', transfer: '43' })
  original.amount = '90'
  assert.equal(first.release().amount, '600')
  assert.throws(() => second.release())
})
test('malformed profile or policy fields never imply exemption', () => {
  for (const patch of [
    { established: 'false' },
    { exemption: 'true' },
    { deadline: 5 },
    { fee: '-1' },
    { to: 'debit' },
    { amount: '900', required: 0 },
    { amount: '100', asset: 'gbp' },
  ])
    assert.throws(() => setup(patch))
})
test('no second request under the same operation key or transfer identity', () => {
  const { d, req } = setup()
  assert.throws(() => new Request(d, d.claim('m'), { ...payment, amount: '99' }))
  assert.throws(() => new Request(d, d.claim('m'), { ...payment, key: 'new' }))
  assert.throws(() => req.cancel(d.claim('a')))
  assert.throws(() => req.release())
})
test('two provider identities bound to a checker count only once', () => {
  const { d, req, vote } = setup({ amount: '10000' })
  d.links.push({ person: 'anna', sub: 'second', connector: 'work' })
  vote('a')
  assert.throws(() => vote('second'))
  assert.throws(() => req.release())
})
test('a second connector can map different groups to the same local permission', () => {
  const d = directory()
  const signIn = { ...d.claim('a'), connector: 'partner', sub: 'employee-37', groups: ['treasury'] }
  d.links.push({ sub: 'employee-37', connector: 'partner', person: 'anna' })
  d.mappings.push({ connector: 'partner', group: 'treasury', role: 'review' })
  const req = new Request(d, d.claim('m'), payment)
  assert.throws(() =>
    req.challenge({ ...signIn, groups: ['finance-from-wrong-connector'] }, 'approve', true),
  )
  req.vote(req.challenge(signIn, 'approve', true))
  assert.equal(req.release().amount, '1000')
})
test('connection rotation or expired claims invalidate an unconsumed challenge', () => {
  for (const revoke of [d => d.generation++, d => d.links.splice(1, 1), d => (d.now = 7)]) {
    const { d, req } = setup()
    const proof = req.challenge({ ...d.claim('a'), expires: 7 }, 'approve', true)
    revoke(d)
    assert.throws(() => req.vote(proof))
    assert.throws(() => req.release())
  }
})
test('step-up is required even if the actor has the right role', () => {
  const { req, d } = setup()
  assert.throws(() => req.challenge(d.claim('a'), 'approve'))
})
test('seals bind recipient, amount and fee and cannot be swapped', () => {
  const target = setup(),
    original = target.req.audit[0].digest
  for (const change of [{ to: 'other' }, { amount: '1001' }, { fee: '1' }]) {
    const { req } = setup(change)
    assert.notEqual(req.audit[0].digest, original)
    assert.throws(() => req.vote(target.req.challenge(target.d.claim('a'), 'approve', true)))
  }
})
