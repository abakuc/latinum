import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { Request, resolve } from '../conformance/authority/fixture.mjs'
import { directory as config, login } from './login.mjs'

const intent = 'synthetic/gbp/cluster-0/transfer-102/2/3/2500/1'
const digest = createHash('sha256')
for (const file of [
  'directory.json',
  'broker.yaml',
  'upstream.yaml',
  '../conformance/authority/transfer.cedar',
  '../conformance/authority/schema.cedarschema',
]) {
  digest.update(readFileSync(new URL(file, import.meta.url))).update('\0')
}
const policy = digest.digest('hex')
const accounts = Object.entries(config.people)
const clock = () => Math.floor(Date.now() / 1000)
function directory() {
  return {
    ...config,
    policy,
    spent: 0n,
    limit: 50000n,
    get now() {
      return clock()
    },
    links: accounts.map(([person, x]) => ({ person, connector: config.connector, sub: x.sub })),
    members: accounts.map(([person, x]) => ({
      person,
      grants: x.grants,
      tenant: config.tenant,
      ledger: config.ledger,
      human: true,
      active: true,
    })),
    mappings: config.mapping.map(x => ({ ...x, connector: config.connector })),
  }
}
const rows = (key, released) => [key, 'audit-' + key, ...(released ? ['charge', 'dispatch'] : [])]
export async function approve(commit, signIn = login) {
  const read = key => commit(key, '', [])
  const d = directory()
  const maker = await signIn('maker', intent)
  assert.equal(resolve(d, maker).person, 'maker')
  assert.throws(() => resolve(d, { ...maker, generation: 0 }))
  const payment = {
    key: intent,
    transfer: '102',
    asset: 'GBP',
    from: '2',
    to: '3',
    amount: '2500',
    fee: '0',
    established: true,
    exemption: false,
    deadline: maker.expires,
  }
  const request = new Request(d, maker, payment)
  const seal = request.audit[0].digest
  const proposal = ['v1', intent, policy, seal, 'maker', maker.expires].join('|')
  assert.equal(await commit('proposal', proposal, rows('proposal', false)), 'created')
  const exact = async () => {
    for (const k of ['proposal', 'audit-proposal']) assert.equal(await read(k), proposal)
  }
  await exact()
  assert.throws(() => request.challenge(maker, 'approve', true))
  const checker = await signIn('checker', seal)
  assert.equal(resolve(d, checker).person, 'checker')
  const challenge = request.challenge(checker, 'approve', true)
  request.vote(challenge)
  assert.throws(() => request.vote(challenge))
  assert.equal(await read('decision'), '')
  // Separate contention key. Neither contestant writes the real dispatch.
  const race = type => commit('race', type, ['race', 'audit-race', type + '-race'])
  const results = await Promise.all([race('stop'), race('release')])
  assert.deepEqual(results.sort(), ['conflict', 'created'])
  const winner = await read('race')
  assert.ok(['release', 'stop'].includes(winner))
  assert.equal(await read('audit-race'), winner)
  assert.equal(await read(winner + '-race'), winner)
  assert.equal(await read((winner === 'stop' ? 'release' : 'stop') + '-race'), '')
  await exact()
  assert.deepEqual(request.release(), payment)
  const released = proposal + '|checker|release'
  const record = () => commit('decision', released, rows('decision', true))
  assert.deepEqual((await Promise.all([record(), record()])).sort(), ['created', 'duplicate'])
  assert.equal(await commit('decision', 'stop', rows('decision', false)), 'conflict')
  for (const k of rows('decision', true)) assert.equal(await read(k), released)
  return { policy, seal, winner }
}
