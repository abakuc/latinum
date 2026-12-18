package lessons

import tb "github.com/tigerbeetle/tigerbeetle-go"

func (c comparison) pending() {
	c.create(plain(9100, 91), plain(9101, 91), plain(9102, 91))
	p := hold(tx(9100, 9100, 9101, 50, 91), 0)
	p.UserData128 = id(11)
	p.UserData64 = 12
	p.UserData32 = 13
	c.post(p)
	for i, tc := range []struct {
		change func(*tb.Transfer)
		status tb.CreateTransferStatus
	}{
		{func(t *tb.Transfer) { t.PendingID = id(0) }, tb.TransferPendingIDMustNotBeZero},
		{func(t *tb.Transfer) { t.PendingID = maximum }, tb.TransferPendingIDMustNotBeIntMax},
		{func(t *tb.Transfer) { t.PendingID = t.ID }, tb.TransferPendingIDMustBeDifferent},
		{func(t *tb.Transfer) { t.PendingID = id(999999) }, tb.TransferPendingTransferNotFound},
		{func(t *tb.Transfer) { t.PendingID = id(9000) }, tb.TransferPendingTransferNotPending},
		{func(t *tb.Transfer) { t.DebitAccountID = id(9102) }, tb.TransferPendingTransferHasDifferentDebitAccountID},
		{func(t *tb.Transfer) { t.CreditAccountID = id(9102) }, tb.TransferPendingTransferHasDifferentCreditAccountID},
		{func(t *tb.Transfer) { t.Ledger = 92 }, tb.TransferPendingTransferHasDifferentLedger},
		{func(t *tb.Transfer) { t.Code = 2 }, tb.TransferPendingTransferHasDifferentCode},
		{func(t *tb.Transfer) { t.Amount = id(51) }, tb.TransferExceedsPendingTransferAmount},
		{func(t *tb.Transfer) { t.Flags = tb.TransferFlags{VoidPendingTransfer: true}.ToUint16() }, tb.TransferPendingTransferHasDifferentAmount},
	} {
		row := resolve(9110+uint64(i), 9100, 10, true)
		tc.change(&row)
		c.t(row, tc.status)
	}
	c.totals(9100, 0, 0, 50, 0)
	full := resolve(9130, 9100, 0, true)
	full.Amount = maximum
	full.UserData32 = 14
	c.post(full)
	posted := c.transfer(9130)
	require(posted.Amount == id(50) && posted.UserData128 == id(11) && posted.UserData64 == 12 && posted.UserData32 == 14 && posted.DebitAccountID == id(9100) && posted.CreditAccountID == id(9101) && posted.Ledger == 91 && posted.Code == 1, "resolution inheritance")
	require(c.transfer(9100).UserData32 == 13, "hold mutated")
	c.t(resolve(9131, 9100, 0, false), tb.TransferPendingTransferAlreadyPosted)
	c.post(hold(tx(9132, 9100, 9101, 3, 91), 0), resolve(9133, 9132, 0, false))
	c.t(resolve(9134, 9132, 3, true), tb.TransferPendingTransferAlreadyVoided)
	c.post(hold(tx(9135, 9100, 9101, 3, 91), 1))
	c.totals(9100, 50, 0, 3, 0)
	c.waitRelease(9100)
	c.t(resolve(9136, 9135, 3, true), tb.TransferPendingTransferExpired)
	for i, debit := range []bool{true, false} {
		n := uint64(9140 + 10*i)
		close := flagged(tx(n, 9100, 9101, 0, 91), tb.TransferFlags{Pending: true, ClosingDebit: debit, ClosingCredit: !debit})
		c.post(close)
		want := tb.TransferDebitAccountAlreadyClosed
		if !debit {
			want = tb.TransferCreditAccountAlreadyClosed
		}
		c.t(tx(n+1, 9100, 9101, 1, 91), want)
		c.t(resolve(n+2, n, 0, true), want)
		c.post(resolve(n+3, n, 0, false), tx(n+4, 9100, 9101, 1, 91))
	}
	c.totals(9100, 52, 0, 0, 0)
}

func (c comparison) overflow() {
	c.create(plain(9200, 92), plain(9201, 92), plain(9202, 92), plain(9203, 92), plain(9204, 92))
	maxPending := hold(tx(9200, 9200, 9201, 0, 92), 0)
	maxPending.Amount = maximum
	maxPosted := tx(9201, 9202, 9203, 0, 92)
	maxPosted.Amount = maximum
	c.post(maxPending, maxPosted)
	c.t(hold(tx(9202, 9200, 9204, 1, 92), 0), tb.TransferOverflowsDebitsPending)
	c.t(hold(tx(9203, 9204, 9201, 1, 92), 0), tb.TransferOverflowsCreditsPending)
	c.t(tx(9204, 9202, 9204, 1, 92), tb.TransferOverflowsDebitsPosted)
	c.t(tx(9205, 9204, 9203, 1, 92), tb.TransferOverflowsCreditsPosted)
	c.t(tx(9206, 9200, 9204, 1, 92), tb.TransferOverflowsDebits)
	c.t(tx(9207, 9204, 9201, 1, 92), tb.TransferOverflowsCredits)
	c.totals(9204, 0, 0, 0, 0)
	// A current replica cannot cross the 63-bit boundary even at maximum timeout.
	const limit uint64 = 1 << 63
	const duration uint64 = (1<<32 - 1) * 1000000000
	start := c.t(hold(tx(9208, 9204, 9202, 1, 92), 1<<32-1), tb.TransferCreated)
	require(start < limit-duration, "unexpected clock range")
	c.post(resolve(9209, 9208, 0, false))
	c.create(account(9210, 92, tb.AccountFlags{CreditsMustNotExceedDebits: true}))
	c.t(tx(9210, 9204, 9210, 1, 92), tb.TransferExceedsDebits)
}

func (c comparison) recipes() {
	// A local fee and two FX legs. No addition across ledgers.
	c.create(plain(9300, 93), plain(9301, 93), plain(9302, 93), limited(9303, 94), plain(9304, 94))
	c.post(tx(9300, 9304, 9303, 151, 94))
	fx := func(n, buy uint64) []tb.Transfer {
		return []tb.Transfer{
			linked(tx(n, 9300, 9301, 101, 93)), linked(tx(n+1, 9300, 9302, 2, 93)), tx(n+2, 9303, 9304, buy, 94),
		}
	}
	c.transfers(fx(9301, 152), tb.TransferLinkedEventFailed, tb.TransferLinkedEventFailed, tb.TransferExceedsCredits)
	c.absent(9301, 9302, 9303)
	c.totals(9300, 0, 0, 0, 0)
	c.totals(9303, 0, 151, 0, 0)
	c.post(fx(9304, 101*3/2)...)
	c.totals(9300, 103, 0, 0, 0)
	c.totals(9301, 0, 101, 0, 0)
	c.totals(9302, 0, 2, 0, 0)
	c.totals(9303, 151, 151, 0, 0)
	c.totals(9304, 151, 151, 0, 0)
	// Independent events on either side of a failed chain survive.
	c.transfers([]tb.Transfer{tx(9310, 9300, 9301, 1, 93), linked(tx(9311, 9300, 9301, 2, 93)), tx(9312, 9300, 9300, 2, 93), tx(9313, 9302, 9301, 1, 93)}, tb.TransferCreated, tb.TransferLinkedEventFailed, tb.TransferAccountsMustBeDifferent, tb.TransferCreated)
	c.absent(9311, 9312)
	c.post(linked(tx(9314, 9300, 9301, 3, 93)), linked(tx(9315, 9302, 9301, 4, 93)), tx(9316, 9300, 9302, 5, 93))
	c.totals(9300, 112, 0, 0, 0)
	c.totals(9301, 0, 110, 0, 0)
	c.totals(9302, 5, 7, 0, 0)
	// A single synthetic sale has a separate allowance in the same minor unit.
	c.create(plain(9400, 95), plain(9401, 95), limited(9402, 96), plain(9403, 96))
	c.post(linked(tx(9400, 9400, 9401, 73, 95)), tx(9401, 9403, 9402, 73, 96))
	sale := c.transfer(9400)
	refund := func(n, ref, amount uint64) []tb.Transfer {
		if id(ref) != sale.ID || amount == 0 {
			return nil
		}
		payment := linked(tx(n, 9401, 9400, amount, 95))
		payment.UserData128 = sale.ID
		payment.Code = 2
		allowance := tx(n+1, 9402, 9403, amount, 96)
		allowance.UserData128 = sale.ID
		return []tb.Transfer{payment, allowance}
	}
	require(refund(9402, 9300, 13) == nil, "unrelated return")
	first := refund(9402, 9400, 13)
	c.post(first...)
	// An existing first row aborts the linked retry. Reconcile both stored rows.
	c.transfers(first, tb.TransferExists, tb.TransferLinkedEventFailed)
	for _, row := range first {
		got := must(c.LookupTransfers([]tb.Uint128{row.ID}))[0]
		row.Timestamp = got.Timestamp
		require(got == row, "return changed")
	}
	c.transfers(refund(9404, 9400, 61), tb.TransferLinkedEventFailed, tb.TransferExceedsCredits)
	c.absent(9404, 9405)
	c.totals(9400, 73, 13, 0, 0)
	c.post(refund(9406, 9400, 60)...)
	c.totals(9400, 73, 73, 0, 0)
	c.totals(9401, 73, 73, 0, 0)
	c.totals(9402, 73, 73, 0, 0)
	require(c.transfer(9400) == sale, "original replaced")
}

func (c comparison) reads() {
	a := account(9600, 97, tb.AccountFlags{History: true})
	a.UserData128 = id(51)
	a.UserData64 = 52
	a.UserData32 = 53
	a.Code = 4
	b := a
	b.ID = id(9601)
	c.create(a, b, plain(9602, 97))
	q := tb.QueryFilter{Ledger: 97, Code: 4, UserData128: id(51), UserData64: 52, UserData32: 53, Limit: 1, Flags: tb.QueryFilterFlags{Reversed: true}.ToUint32()}
	newest := must(c.QueryAccounts(q))
	require(len(newest) == 1 && newest[0].ID == b.ID, "account order")
	q.TimestampMax = newest[0].Timestamp - 1
	older := must(c.QueryAccounts(q))
	require(len(older) == 1 && older[0].ID == a.ID, "account cursor")
	q.TimestampMax = 0
	q.UserData32++
	require(len(must(c.QueryAccounts(q))) == 0, "account intersection")
	x, y := tx(9600, 9600, 9601, 7, 97), tx(9601, 9601, 9600, 2, 97)
	x.UserData64 = 42
	y.UserData64 = 42
	c.post(x, y, tx(9602, 9600, 9602, 1, 97))
	q = tb.QueryFilter{Ledger: 97, UserData64: 42, Limit: 5, Flags: 1}
	rows := must(c.QueryTransfers(q))
	require(len(rows) == 2 && rows[0].ID == y.ID && rows[1].ID == x.ID, "transfer order")
	q.TimestampMin = rows[1].Timestamp + 1
	q.Flags = 0
	require(len(must(c.QueryTransfers(q))) == 1, "transfer cursor")
	f := tb.AccountFilter{AccountID: a.ID, UserData64: 42, Limit: 5, Flags: tb.AccountFilterFlags{Debits: true, Credits: true, Reversed: true}.ToUint32()}
	history := must(c.GetAccountTransfers(f))
	snap := must(c.GetAccountBalances(f))
	require(len(history) == 2 && len(snap) == 2 && history[0] == rows[0] && history[1] == rows[1], "history intersection")
	for i, r := range history {
		require(snap[i].Timestamp == r.Timestamp, "balance timestamp")
	}
	require(snap[0].CreditsPosted == id(2) && snap[0].DebitsPosted == id(7) && snap[1].CreditsPosted == id(0), "post-event history")
	f.TimestampMin = rows[0].Timestamp
	f.TimestampMax = f.TimestampMin
	f.Flags = tb.AccountFilterFlags{Credits: true}.ToUint32()
	require(len(must(c.GetAccountTransfers(f))) == 1, "inclusive bounds")
	f.Flags = tb.AccountFilterFlags{Debits: true}.ToUint32()
	require(len(must(c.GetAccountTransfers(f))) == 0, "wrong side")
	f.Flags = 0
	require(len(must(c.GetAccountBalances(f))) == 0, "missing side")
	q.Limit = 0
	require(len(must(c.QueryTransfers(q))) == 0, "zero limit")
	q = tb.QueryFilter{Ledger: 97, Limit: 5}
	require(len(must(c.QueryAccounts(q))) == 3, "unfiltered accounts")
	q.Reserved[0] = 1
	require(len(must(c.QueryAccounts(q))) == 0, "reserved bytes")
	other := must(tb.NewClient(id(0), "127.0.0.1:3000"))
	defer other.Close()
	found := must(other.LookupTransfers([]tb.Uint128{id(998877), x.ID}))
	require(len(found) == 1 && found[0] == rows[1], "cross-session lookup")
}
