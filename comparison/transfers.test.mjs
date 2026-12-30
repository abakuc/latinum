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

test('a closed refusal is reported as refused with no ledger IDs', () => {
  const closed = { ...view, items: [{ ...item, status: 'refused' }] }
  const refused = { operation: 'one', amount: '1000', payee: 'supplier', status: 'refused', postings: [] }
  const [row] = transfers(closed, { ...snapshot, history: [refused] })
  assert.equal(row.status, 'refused')
  assert(!('settlementId' in row) && !('reservationId' in row))
  for (const history of [
    [], [leg], [{ ...refused, settlement: '18' }], [{ ...refused, reservation: '17' }],
    [{ ...refused, postings: [leg] }], [{ ...refused, status: undefined }], [{ ...refused, amount: '1' }],
  ]) assert.equal(transfers(closed, { ...snapshot, history }), null)
  // A refused history row never settles a released item.
  assert.equal(transfers(view, { ...snapshot, history: [{ ...refused }] }), null)
})
