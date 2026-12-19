import assert from 'node:assert/strict'
import test from 'node:test'
import { transfers } from './transfers.mjs'

const item = { id: 'one', status: 'released', amount: 1000, payee: 'supplier' }
const view = { scope: 'north/gbp7', revision: 4, items: [item] }
const leg = { operation: 'one', amount: '1000', payee: 'supplier', reservation: '17', settlement: '18' }
const snapshot = {
  scope: view.scope, revision: 4, currency: 'GBP', scale: 7, asOf: 1, evidence: 'a'.repeat(64),
  history: [leg, { ...leg, operation: 'hidden' }],
}

test('only visible transfers are returned and settlement requires matching ledger evidence', () => {
  const rows = transfers(view, snapshot)
  assert.equal(rows.length, 1)
  assert.equal(rows[0].status, 'settled')
  assert.equal(rows[0].amount, '1000')
  assert.equal(rows[0].transferId, 'one')
  assert.equal(rows[0].settlementId, '18')
  for (const patch of [
    { scope: 'south/gbp7' }, { revision: 5 }, { history: [] }, { history: [leg, leg] },
    { history: [{ ...leg, amount: '1' }] }, { history: [{ ...leg, payee: 'other' }] },
  ]) assert.equal(transfers(view, { ...snapshot, ...patch }), null)
  const waiting = { ...view, items: [{ ...item, status: 'open' }] }
  assert.equal(transfers(waiting, snapshot), null)
  const [open] = transfers(waiting, { ...snapshot, history: [] })
  assert.equal(open.status, 'open')
  assert(!('settlementId' in open))
})
