// Run after cleanup. Bind the snapshot to this exact synthetic operation.
// This is consistency checking of supplied rows, not independent observation.
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync } from 'node:fs'
import { createHash } from 'node:crypto'

const [provider, revision, file, out] = process.argv.slice(2)
const raw = readFileSync(file)
const value = JSON.parse(raw)
const hash = x => createHash('sha256').update(x).digest('hex')
assert.match(revision, /^[0-9a-f]{40}$/)
function parse() {
  switch (provider) {
    case 'aws':
      assert.equal(value.Count, 9)
      assert.equal(value.ScannedCount, 9)
      return value.Items.map(r => [r.id.S, r.payload.S])
    case 'cloudflare':
      return value.entries.map(r => [r.key, r.value])
    case 'postgres':
      assert.equal(value.count, 9)
      return value.rows.map(r => [r.id, r.payload])
    case 'gcp':
      return value.documents.map(r => {
        const base = 'projects/demo-latinum/databases/(default)/documents/ledger/'
        assert(r.name.startsWith(base))
        return [r.name.slice(base.length), r.fields.payload.stringValue]
      })
    default:
      throw Error('unsupported profile')
  }
}
const entries = parse()
const db = new Map(entries)
assert.equal(entries.length, 9)
assert.equal(db.size, 9)
const winner = db.get('race')
assert(['stop', 'release'].includes(winner))
assert.equal(db.get('audit-race'), winner)
assert.equal(db.get(winner + '-race'), winner)
const proposal = db.get('proposal')
assert.equal(db.get('audit-proposal'), proposal)
const [version, key, policy, seal, maker, seconds] = proposal.split('|')
assert.equal(proposal.split('|').length, 6)
assert.equal(version, 'v1')
assert.equal(maker, 'maker')
assert.equal(key, 'synthetic/gbp/cluster-0/transfer-102/2/3/2500/1')
assert.equal(policy, 'c9f21531018e9cef02e55f5bdfe67d26b1490f2aa3a0f3b2e28bb0f0c71b2035')
const deadline = Number(seconds)
assert(Number.isSafeInteger(deadline) && deadline > 0 && String(deadline) === seconds)
const payment = {
  key,
  transfer: '102',
  asset: 'GBP',
  from: '2',
  to: '3',
  amount: '2500',
  fee: '0',
  established: true,
  exemption: false,
  deadline,
}
assert.equal(
  hash(
    JSON.stringify({
      tenant: 'synthetic',
      ledger: '1',
      author: maker,
      policy,
      generation: 1,
      required: 1,
      payment,
    }),
  ),
  seal,
)
for (const k of ['decision', 'audit-decision', 'charge', 'dispatch'])
  assert.equal(db.get(k), proposal + '|checker|release')
writeFileSync(
  out,
  JSON.stringify({
    provider,
    revision,
    snapshot: hash(raw),
    seal,
    maker,
    checker: 'checker',
    decision: 'release',
  }),
  { flag: 'wx' },
)
