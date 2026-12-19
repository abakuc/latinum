// Package detail renders an already authorised account without access to session state.
package detail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"strings"
	"time"
)

type View struct {
	Currency, Available string
	Scale               int
	AsOf                int64
	Account             struct {
		Address, Type, Normal, ID, Debits, Credits, DebitsPending, CreditsPending string
	}
	balance, stamp string
}

func (v View) money(n *big.Int) string {
	digits := new(big.Int).Abs(n).String()
	if len(digits) <= v.Scale {
		digits = strings.Repeat("0", v.Scale+1-len(digits)) + digits
	}
	split := len(digits) - v.Scale
	units, frac := digits[:split], strings.TrimRight(digits[split:], "0")
	for i := len(units) - 3; i > 0; i -= 3 {
		units = units[:i] + "," + units[i:]
	}
	for len(frac) < 2 {
		frac += "0"
	}
	prefix := v.Currency + " "
	if v.Currency == "GBP" {
		prefix = "£"
	}
	if n.Sign() < 0 {
		prefix = "−" + prefix
	}
	return prefix + units + "." + frac
}

func Render(in io.Reader, out io.Writer) error {
	var v View
	if err := json.NewDecoder(in).Decode(&v); err != nil {
		return err
	}
	a := &v.Account
	if v.Scale < 0 || v.Scale > 7 || len(v.Currency) != 3 || a.ID == "" || a.Address == "" || (a.Normal != "debit" && a.Normal != "credit") || v.AsOf <= 0 {
		return errors.New("incomplete view")
	}
	var totals [5]big.Int
	for i, p := range []*string{&a.Debits, &a.Credits, &a.DebitsPending, &a.CreditsPending, &v.Available} {
		if _, ok := totals[i].SetString(*p, 10); !ok || totals[i].Sign() < 0 || totals[i].BitLen() > 128 || totals[i].String() != *p {
			return errors.New("invalid units")
		}
		*p = v.money(&totals[i])
	}
	balance := new(big.Int).Sub(&totals[1], &totals[0])
	if a.Normal == "debit" {
		balance.Neg(balance)
	}
	v.balance = v.money(balance)
	v.stamp = time.UnixMilli(v.AsOf).UTC().Format("2006-01-02 15:04:05 UTC")
	return account(v).Render(context.Background(), out)
}
