// The caller supplies the authorised queue view at the snapshot revision.
// Reconciliation evidence describes the ledger, not a signature over the queue.
export function transfers(view, snapshot) {
  if (view.scope !== snapshot.scope || view.revision !== snapshot.revision) return null
  const { scope, currency, scale, revision, asOf, evidence } = snapshot
  const posted = new Map(snapshot.history.map(row => [row.operation, row]))
  if (posted.size !== snapshot.history.length) return null
  const result = []
  for (const item of view.items) {
    const { id: transferId, payee, status } = item
    const amount = String(item.amount)
    const row = posted.get(transferId)
    if ((status === 'released') !== !!row) return null
    const transfer = { transferId, scope, currency, scale, amount, payee, status, revision, asOf, evidence }
    if (item.plan) transfer.plan = item.plan
    if (row) {
      if (row.payee !== payee || row.amount !== amount) return null
      transfer.status = 'settled'
      if (row.postings) transfer.postings = row.postings
      if (!row.postings || row.postings.length === 1) {
        transfer.reservationId = row.reservation
        transfer.settlementId = row.settlement
      }
    }
    result.push(transfer)
  }
  return result
}
