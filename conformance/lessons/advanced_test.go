package lessons

import tb "github.com/tigerbeetle/tigerbeetle-go"

func advanced(c session, run func(string, func())) {
	run("021", func() {
		c.create(plain(211, 21), plain(212, 21))
		c.expect([]tb.Transfer{linked(tx(211, 211, 212, 12, 21)), tx(212, 212, 212, 2, 21)}, tb.TransferLinkedEventFailed, tb.TransferAccountsMustBeDifferent)
		c.absent(211, 212)
		c.totals(211, 0, 0, 0, 0)
		c.totals(212, 0, 0, 0, 0)
	})
	run("022", func() {
		c.create(plain(221, 22), plain(222, 22), plain(223, 22), plain(224, 22))
		c.expect([]tb.Transfer{linked(tx(221, 221, 222, 20, 22)), linked(tx(222, 221, 223, 30, 22))}, tb.TransferLinkedEventFailed, tb.TransferLinkedEventChainOpen)
		c.absent(221, 222)
		for a := uint64(221); a <= 224; a++ {
			c.totals(a, 0, 0, 0, 0)
		}
		c.post(linked(tx(223, 221, 222, 20, 22)), linked(tx(224, 221, 223, 30, 22)), tx(225, 221, 224, 40, 22))
		c.totals(221, 90, 0, 0, 0)
		for i, v := range []uint64{20, 30, 40} {
			c.totals(222+uint64(i), 0, v, 0, 0)
		}
	})
	run("023", func() {
		c.create(plain(231, 23), plain(232, 23), plain(233, 230), plain(234, 230))
		c.post(linked(tx(231, 231, 232, 8, 23)), tx(232, 233, 234, 9, 230))
		c.expect([]tb.Transfer{linked(tx(233, 231, 232, 8, 23)), tx(234, 233, 232, 9, 230)}, tb.TransferLinkedEventFailed, tb.TransferAccountsMustHaveTheSameLedger)
		c.absent(233, 234)
		c.totals(231, 8, 0, 0, 0)
		c.totals(232, 0, 8, 0, 0)
		c.totals(233, 9, 0, 0, 0)
		c.totals(234, 0, 9, 0, 0)
	})
	run("024", func() {
		c.create(plain(241, 24), plain(242, 24))
		c.post(hold(tx(241, 241, 242, 70, 24), 0), hold(tx(242, 241, 242, 10, 24), 0))
		c.totals(241, 0, 0, 80, 0)
		c.post(resolve(243, 241, 70, true), resolve(244, 242, 0, false))
		c.expect([]tb.Transfer{resolve(245, 241, 70, true), resolve(246, 9999, 0, false), resolve(247, 242, 10, true)}, tb.TransferPendingTransferAlreadyPosted, tb.TransferPendingTransferNotFound, tb.TransferPendingTransferAlreadyVoided)
		c.totals(241, 70, 0, 0, 0)
		c.totals(242, 0, 70, 0, 0)
	})
	run("025", func() {
		c.create(plain(251, 25), plain(252, 25))
		c.post(hold(tx(251, 251, 252, 8, 25), 60), hold(tx(252, 251, 252, 5, 25), 1))
		c.post(resolve(253, 251, 8, true))
		c.totals(251, 8, 0, 5, 0)
		c.waitRelease(251)
		c.expect([]tb.Transfer{resolve(254, 252, 5, true)}, tb.TransferPendingTransferExpired)
		c.totals(252, 0, 8, 0, 0)
	})
	run("026", func() {
		c.create(plain(261, 26), plain(262, 26))
		c.post(hold(tx(261, 261, 262, 70, 26), 0))
		c.expect([]tb.Transfer{resolve(262, 261, 71, true)}, tb.TransferExceedsPendingTransferAmount)
		c.totals(261, 0, 0, 70, 0)
		c.post(resolve(263, 261, 25, true))
		c.totals(261, 25, 0, 0, 0)
		c.totals(262, 0, 25, 0, 0)
	})
	run("027", func() {
		c.create(plain(271, 27), plain(272, 27), plain(273, 27))
		c.post(tx(271, 271, 272, 19, 27))
		debit := tb.TransferFlags{BalancingDebit: true}
		credit := tb.TransferFlags{BalancingCredit: true}
		c.post(flagged(tx(272, 271, 273, 100, 27), debit), flagged(tx(273, 273, 272, 100, 27), credit))
		require(c.transfer(272).Amount == id(0) && c.transfer(273).Amount == id(0), "reversed sweep")
		c.post(flagged(tx(274, 272, 273, 100, 27), debit), flagged(tx(275, 273, 271, 100, 27), credit))
		c.totals(271, 19, 19, 0, 0)
		c.totals(272, 19, 19, 0, 0)
		c.totals(273, 19, 19, 0, 0)
	})
	run("028", func() {
		c.create(limited(281, 28), limited(282, 28), plain(283, 28))
		c.post(tx(281, 283, 281, 40, 28), tx(282, 283, 282, 39, 28))
		c.post(linked(tx(283, 281, 283, 40, 28)), tx(284, 283, 281, 40, 28))
		c.expect([]tb.Transfer{linked(tx(285, 282, 283, 40, 28)), tx(286, 283, 282, 40, 28)}, tb.TransferExceedsCredits, tb.TransferLinkedEventFailed)
		c.totals(281, 40, 80, 0, 0)
		c.totals(282, 0, 39, 0, 0)
		c.totals(283, 119, 40, 0, 0)
	})
	run("029", func() {
		c.create(plain(291, 29), plain(292, 29), account(293, 29, tb.AccountFlags{CreditsMustNotExceedDebits: true}))
		c.post(tx(291, 291, 292, 35, 29))
		// Reserve the entire resulting balance against a temporary ceiling.
		check := func(n, v uint64) []tb.Transfer {
			probe := flagged(tx(n+2, 292, 293, 100, 29), tb.TransferFlags{BalancingDebit: true, Pending: true})
			return []tb.Transfer{linked(tx(n, 291, 292, v, 29)), linked(tx(n+1, 293, 291, 50, 29)), linked(probe), linked(resolve(n+3, n+2, 0, false)), tx(n+4, 291, 293, 50, 29)}
		}
		failed := tb.TransferLinkedEventFailed
		c.expect(check(2901, 16), failed, failed, tb.TransferExceedsDebits, failed, failed)
		c.totals(292, 0, 35, 0, 0)
		c.totals(293, 0, 0, 0, 0)
		c.post(check(2911, 15)...)
		c.totals(292, 0, 50, 0, 0)
		c.totals(293, 50, 50, 0, 0)
		c.totals(291, 100, 50, 0, 0)
	})
	run("030", func() {
		c.create(plain(301, 30), plain(302, 30))
		original := tx(301, 301, 302, 73, 30)
		c.post(original)
		adjust := func(n, ref, v uint64) bool {
			if id(ref) != original.ID {
				return false
			}
			tr := tx(n, 302, 301, v, 30)
			tr.UserData128 = id(ref)
			tr.Code = 2
			c.post(tr)
			return c.transfer(n).UserData128 == original.ID
		}
		require(!adjust(302, 9999, 13), "foreign reference")
		c.absent(302)
		require(adjust(303, 301, 13), "correction")
		c.totals(301, 73, 13, 0, 0)
		require(adjust(304, 301, 60), "reverse remainder")
		c.totals(301, 73, 73, 0, 0)
		c.totals(302, 73, 73, 0, 0)
		require(c.transfer(301).Amount == id(73), "original changed")
	})
	run("031", func() {
		c.create(limited(311, 31), plain(312, 31))
		c.post(tx(311, 312, 311, 2, 31))
		c.post(hold(tx(312, 311, 312, 1, 31), 2), hold(tx(313, 311, 312, 1, 31), 2))
		c.expect([]tb.Transfer{hold(tx(314, 311, 312, 1, 31), 2)}, tb.TransferExceedsCredits)
		c.totals(311, 0, 2, 2, 0)
		c.waitRelease(311)
		c.post(hold(tx(315, 311, 312, 1, 31), 2))
		c.totals(311, 0, 2, 1, 0)
	})
	run("032", func() {
		c.create(limited(321, 32), plain(322, 32))
		c.post(tx(321, 322, 321, 20, 32))
		c.post(hold(tx(322, 321, 322, 8, 32), 60))
		c.expect([]tb.Transfer{hold(tx(323, 321, 322, 13, 32), 2)}, tb.TransferExceedsCredits)
		c.post(hold(tx(324, 321, 322, 12, 32), 2))
		c.totals(321, 0, 20, 20, 0)
		c.waitPending(321, 8)
		c.totals(321, 0, 20, 8, 0)
	})
	run("033", func() {
		c.create(plain(331, 33), plain(332, 33), limited(333, 330), plain(334, 330))
		c.post(tx(331, 334, 333, 12, 330))
		payment := func(n, v uint64) []tb.Transfer {
			return []tb.Transfer{linked(tx(n, 331, 332, v, 33)), hold(tx(n+1, 333, 334, v, 330), 2)}
		}
		c.post(payment(332, 12)...)
		c.expect(payment(334, 1), tb.TransferLinkedEventFailed, tb.TransferExceedsCredits)
		c.absent(334, 335)
		c.totals(331, 12, 0, 0, 0)
		c.totals(332, 0, 12, 0, 0)
		c.totals(333, 0, 12, 12, 0)
		c.waitRelease(333)
		c.post(payment(336, 1)...)
		c.totals(331, 13, 0, 0, 0)
		c.totals(333, 0, 12, 1, 0)
	})
}
