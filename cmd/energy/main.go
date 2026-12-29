// Command energy compares one synthetic session on a private disposable socket.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/abakuc/latinum/domains/energy"
)

type client struct {
	http  *http.Client
	token string
}

func (c client) request(path string, body any) ([]byte, error) {
	method := "GET"
	var data []byte
	if body != nil {
		method = "POST"
		data, _ = json.Marshal(body)
	}
	req, err := http.NewRequest(method, "http://ledger"+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s returned %d", path, res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(b) > 65536 {
		return nil, errors.New("incomplete response")
	}
	return b, nil
}
func (c client) match(path string, want any) error {
	raw, err := c.request(path, nil)
	if err != nil {
		return err
	}
	var got any
	if err = json.Unmarshal(raw, &got); err != nil {
		return err
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if !bytes.Equal(a, b) {
		return fmt.Errorf("discrepancy at %s", path)
	}
	return nil
}
func (c client) inspect(b energy.Book, posted bool) error {
	n := 3
	amount := "0"
	if posted {
		n++
		amount = b.Entries[3]["amount"].(string)
	}
	prefix := fmt.Sprintf("?ledger=%d", b.Ledger)
	statement := map[string]any{"next": n, "end": n, "entries": b.Entries[:n]}
	if err := c.match("/statements"+prefix+"&offset=0&end=0", statement); err != nil {
		return err
	}
	accounts := []map[string]any{}
	for i := 1; i <= 2; i++ {
		row := b.Entries[i]
		totals := map[string]any{"account": row["account"], "normal": row["normal"], "debitsPosted": "0", "creditsPosted": "0", "debitsPending": "0", "creditsPending": "0"}
		totals[row["normal"].(string)+"sPosted"] = amount
		accounts = append(accounts, totals)
	}
	return c.match("/reconciliation"+prefix, map[string]any{"status": "matched", "definition": definition(b), "accounts": accounts})
}
func definition(b energy.Book) map[string]any {
	return map[string]any{"ledger": b.Ledger, "asset": b.Asset, "scale": 7}
}

// Exclusive creation plus directory sync puts uncertainty on disk before I/O.
// A truncated intent blocks recovery. Never reissue an uncertain transfer.
func intent(dir, name string, payload []byte) (bool, error) {
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		prior, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(prior, payload) {
			return false, errors.New("intent conflict")
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	if _, err = f.Write(payload); err != nil {
		return false, err
	}
	if err = f.Sync(); err != nil {
		return false, err
	}
	d, err := os.Open(dir)
	if err != nil {
		return false, err
	}
	defer d.Close()
	return true, d.Sync()
}
func run(dir string, raw []byte) error {
	books, err := energy.Plan(raw)
	if err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return errors.New("private disposable directory required")
	}
	data, err := os.ReadFile(filepath.Join(dir, "access.json"))
	if err != nil {
		return err
	}
	var grants []struct {
		Token, Tenant      string
		Register, Transfer bool
		Scope              map[string]any
	}
	if json.Unmarshal(data, &grants) != nil || len(grants) != 2 || grants[0].Token == grants[1].Token {
		return errors.New("two distinct grants required")
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", filepath.Join(dir, "ledger.sock"))
	}}
	defer transport.CloseIdleConnections()
	httpClient := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var clients []client
	for i, g := range grants {
		scope, _ := json.Marshal(g.Scope)
		expected, _ := json.Marshal(definition(books[i]))
		if g.Tenant != "ev01" || len(g.Token) < 32 || !g.Register || !g.Transfer || !bytes.Equal(scope, expected) {
			return errors.New("invalid EV-01 grant")
		}
		clients = append(clients, client{httpClient, g.Token})
	}
	plan, _ := json.Marshal([]any{"ev01", string(bytes.TrimSpace(raw)), books})
	if _, err = os.Lstat(filepath.Join(dir, "ev01.plan")); errors.Is(err, os.ErrNotExist) {
		for _, c := range clients {
			if err = c.match("/ledgers", []any{}); err != nil {
				return err
			}
		}
	}
	if _, err = intent(dir, "ev01.plan", plan); err != nil {
		return err
	}
	_, readyErr := os.Lstat(filepath.Join(dir, "registered"))
	if errors.Is(readyErr, os.ErrNotExist) {
		for i, b := range books {
			c := clients[i]
			for j, path := range []string{"/ledgers", "/accounts", "/accounts"} {
				// Registration alone is idempotent by exact identity and content.
				if _, err = c.request(path, b.Entries[j]); err != nil {
					return err
				}
			}
			if err = c.inspect(b, false); err != nil {
				return err
			}
		}
	}
	if _, err = intent(dir, "registered", plan); err != nil {
		return err
	}
	for i, b := range books {
		if err = clients[i].match("/ledgers", []any{definition(b)}); err != nil {
			return err
		}
	}
	for i, b := range books {
		c := clients[i]
		path := b.Asset + ".intent"
		if _, err = os.Lstat(filepath.Join(dir, path)); errors.Is(err, os.ErrNotExist) {
			if err = c.inspect(b, false); err != nil {
				return err
			}
		}
		send, err := intent(dir, path, plan)
		if err != nil {
			return err
		}
		if send {
			if _, err = c.request("/transfers", b.Entries[3]); err != nil {
				return fmt.Errorf("%s outcome unknown: %w", b.Asset, err)
			}
		}
		if err = c.inspect(b, true); err != nil {
			return fmt.Errorf("%s unresolved: %w", b.Asset, err)
		}
	}
	return nil
}
func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: energy PRIVATE_DIRECTORY < trace.json")
		os.Exit(2)
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 4097))
	if err == nil && len(data) > 4096 {
		err = errors.New("oversized plan")
	}
	if err == nil {
		err = run(os.Args[1], data)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("EV-01 reconciled: 33 kWh, GBP 2.31 driver payable, zero pending")
}
