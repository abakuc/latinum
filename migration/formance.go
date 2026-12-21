package migration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"regexp"
	"strconv"
)

// A bounded synthetic export of ordered, posted movements only. The adapter
// never guesses a posting from account balances, metadata or reservations.
type sourceBatch struct {
	ID       string          `json:"id"`
	Postings []sourcePosting `json:"postings"`
}
type sourcePosting struct {
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Amount      string `json:"amount"`
	Asset       string `json:"asset"`
}
type sourceFile struct {
	Format   string `json:"format"`
	Tenant   string `json:"tenant"`
	Export   string `json:"export"`
	Accounts []struct {
		Address string `json:"address"`
		Asset   string `json:"asset"`
	} `json:"accounts"`
	Batches []sourceBatch `json:"batches"`
}

var denomination = regexp.MustCompile(`^([A-Z][A-Z0-9]{0,15})/(0|[1-9]|[12][0-9]|3[0-8])$`)
var batchID = regexp.MustCompile(`^(0|[1-9][0-9]{0,38})$`)

func scaleSeven(units string, scale int) (string, error) {
	if !amount.MatchString(units) {
		return "", blocked
	}
	n, _ := new(big.Int).SetString(units, 10)
	if n.BitLen() > 128 {
		return "", blocked
	}
	n.Mul(n, big.NewInt(10000000))
	divisor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
	var residue big.Int
	n.QuoRem(n, divisor, &residue)
	if residue.Sign() != 0 || n.BitLen() > 128 {
		return "", blocked
	}
	return n.String(), nil
}

// NormalizeFormance retains the exact source in the trusted staging directory.
// The tenant, number of expected postings and byte digest come from outside the file.
// Return only a proposal for inspection and independently pinned Replay.
func NormalizeFormance(ctx context.Context, dir, tenant, want string, count int, source io.Reader) (Input, error) {
	if err := ctx.Err(); err != nil {
		return Input{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(source, maxBytes+1))
	if err != nil || len(raw) > maxBytes || fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != want || count <= 0 || count > 4096 {
		return Input{}, blocked
	}
	var f sourceFile
	if json.Unmarshal(raw, &f) != nil || f.Format != "synthetic-formance-v1" || f.Tenant != tenant || !identifier.MatchString(tenant) || !identifier.MatchString(f.Export) || len(f.Accounts) > 1024 || len(f.Batches) > count {
		return Input{}, blocked
	}
	encoded, err := json.Marshal(f)
	var compact bytes.Buffer
	if err != nil || json.Compact(&compact, raw) != nil || !bytes.Equal(encoded, compact.Bytes()) {
		return Input{}, blocked
	}
	out := Input{SourceID: "formance:" + f.Export, Snapshot: Snapshot{Tenant: tenant, Scale: 7, Count: count}, Financial: Financial{Version: "formance-identity-v1", Accounts: map[string]string{}}}
	if !identifier.MatchString(out.SourceID) {
		return Input{}, blocked
	}
	assets := map[string]string{}
	scales := map[string]string{}
	for _, a := range f.Accounts {
		parts := denomination.FindStringSubmatch(a.Asset)
		if parts == nil || !identifier.MatchString(a.Address) || assets[a.Address] != "" || (scales[parts[1]] != "" && scales[parts[1]] != a.Asset) {
			return Input{}, blocked
		}
		assets[a.Address] = a.Asset
		scales[parts[1]] = a.Asset
		out.Snapshot.Accounts = append(out.Snapshot.Accounts, Account{a.Address, parts[1]})
		out.Financial.Accounts[a.Address] = a.Address
	}
	seen := map[string]bool{}
	for _, b := range f.Batches {
		if !batchID.MatchString(b.ID) || seen[b.ID] || len(b.Postings) == 0 || len(b.Postings) > count-len(out.Snapshot.Events) {
			return Input{}, blocked
		}
		seen[b.ID] = true
		for i, p := range b.Postings {
			parts := denomination.FindStringSubmatch(p.Asset)
			if parts == nil || assets[p.Source] != p.Asset || assets[p.Destination] != p.Asset {
				return Input{}, blocked
			}
			scale, _ := strconv.Atoi(parts[2])
			units, err := scaleSeven(p.Amount, scale)
			if err != nil {
				return Input{}, err
			}
			out.Snapshot.Events = append(out.Snapshot.Events, Event{Sequence: len(out.Snapshot.Events) + 1, ID: b.ID + ":" + strconv.Itoa(i+1), Kind: "transfer", Debit: p.Source, Credit: p.Destination, Asset: parts[1], Amount: units, Linked: i < len(b.Postings)-1})
		}
	}
	if _, err := project(ctx, out.Snapshot, out.Financial); err != nil {
		return Input{}, err
	}
	if encoded, err := json.Marshal(out); err != nil || len(encoded) > maxBytes {
		return Input{}, blocked
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return Input{}, blocked
	}
	name := digest([]string{tenant, out.SourceID})[7:] + ".raw"
	if err := publish(ctx, dir, name, raw); err != nil {
		return Input{}, err
	}
	return out, nil
}
