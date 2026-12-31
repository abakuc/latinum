package latinum

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"time"
)

var (
	ErrUnknown  = errors.New("unknown outcome, reconcile before identical retry")
	ErrConflict = errors.New("conflicting terms")
	ErrMismatch = errors.New("reconciliation mismatch")
	ErrDenied   = errors.New("access denied")
	ErrInvalid  = errors.New("invalid request")
	// ErrRefused is final. The ledger refused these exact terms, for example
	// because an account would be in minus, and nothing was posted or held. The
	// request ID stays used. A new attempt needs a new one.
	ErrRefused = errors.New("refused by the ledger, nothing posted")
)

type Config struct {
	URL, AllowedOrigin, Tenant, Profile string
	RootCAs                             *x509.CertPool
	Token                               func(context.Context) (string, error)
}
type Client struct {
	cfg  Config
	http *http.Client
}
type Instruction struct {
	Kind         string `json:"kind"`
	Request      string `json:"requestId"`
	Ledger       uint32 `json:"ledger"`
	Asset        string `json:"asset,omitempty"`
	Account      string `json:"account,omitempty"`
	Normal       string `json:"normal,omitempty"`
	Debit        string `json:"debit,omitempty"`
	Credit       string `json:"credit,omitempty"`
	Amount       string `json:"amount,omitempty"`
	Pending      string `json:"pendingId,omitempty"`
	SecondDebit  string `json:"secondDebit,omitempty"`
	SecondCredit string `json:"secondCredit,omitempty"`
	SecondAmount string `json:"secondAmount,omitempty"`
	// SettledAt is when the money moved outside, as a UTC time or only a date.
	// Set it only on a host with the "settled-at" capability.
	SettledAt string `json:"settledAt,omitempty"`
}
type Balance struct {
	Account, Normal                                            string
	DebitsPosted, CreditsPosted, DebitsPending, CreditsPending string
}
type Definition struct {
	Ledger uint32
	Asset  string
	Scale  int
}
type Snapshot struct {
	Status     string
	Definition Definition
	Accounts   []Balance
}
type Page struct {
	Entries []Instruction
	Next    int
	End     int
}

// Refusal is an instruction without financial effect and the engine's reasons.
type Refusal struct {
	Instruction
	Codes []string `json:"codes"`
}
type RefusalPage struct {
	Entries []Refusal
	Next    int
	End     int
}

func Connect(ctx context.Context, c Config) (*Client, error) {
	return connect(ctx, c, "")
}

// ConnectLocal requires a private socket and the installation-specific certificate.
func ConnectLocal(ctx context.Context, c Config, socket string) (*Client, error) {
	if socket == "" || c.RootCAs == nil || c.URL != "https://localhost" {
		return nil, ErrUnavailable
	}
	return connect(ctx, c, socket)
}
func connect(ctx context.Context, c Config, socket string) (*Client, error) {
	if ExternalOrigin(c.URL, c.AllowedOrigin) != nil || c.Token == nil || c.Tenant == "" {
		return nil, ErrUnavailable
	}
	client := &Client{c, &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: c.RootCAs, MinVersion: tls.VersionTLS12}}, Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if socket != "" {
		client.http.Transport.(*http.Transport).DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}
	}
	if err := client.Ready(ctx); err != nil {
		client.Close()
		return nil, err
	}
	return client, nil
}
func (c *Client) Close() { c.http.CloseIdleConnections() }
func (c *Client) call(ctx context.Context, path string, in *Instruction, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tok, err := c.cfg.Token(ctx)
	if err != nil || tok == "" {
		return ErrDenied
	}
	method := "GET"
	var body []byte
	if in != nil {
		method = "POST"
		body, _ = json.Marshal(in)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.URL+path, bytes.NewReader(body))
	if err != nil {
		return ErrInvalid
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.Join(ErrUnknown, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || len(data) >= 1<<20 {
		return ErrUnknown
	}
	switch resp.StatusCode {
	case 401, 403:
		return ErrDenied
	case 400:
		return ErrInvalid
	case 409:
		switch string(bytes.TrimSpace(data)) {
		case `"conflict"`:
			return ErrConflict
		case `"mismatch"`:
			return ErrMismatch
		case `"refused"`:
			if in != nil {
				return ErrRefused
			}
		}
	case 200:
		if resp.Header.Get("Cache-Control") != "no-store" {
			return ErrUnknown
		}
		if path == "/ready" {
			if err := CheckReadiness(data, c.cfg.Tenant, c.cfg.Profile); err != nil || out == nil {
				return err
			}
			return json.Unmarshal(data, out)
		}
		if !json.Valid(data) {
			return ErrUnknown
		}
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		if d.Decode(out) == nil {
			if in != nil {
				var keys map[string]any
				_ = json.Unmarshal(body, &keys)
				names := []string{}
				for k := range keys {
					names = append(names, k)
				}
				if !exactObject(data, names...) {
					return ErrUnknown
				}
			}
			return nil
		}
	}
	return ErrUnknown
}
func (c *Client) Ready(ctx context.Context) error { return c.call(ctx, "/ready", nil, nil) }

// Requires returns ErrUnavailable unless the host lists the capability. Check
// "never-minus" before relying on the ledger to refuse an overspend.
func (c *Client) Requires(ctx context.Context, capability string) error {
	var r Readiness
	if err := c.call(ctx, "/ready", nil, &r); err != nil {
		return err
	}
	if !slices.Contains(r.Capabilities, capability) {
		return ErrUnavailable
	}
	return nil
}

var digits = regexp.MustCompile("^[1-9][0-9]{0,38}$")

func (c *Client) Submit(ctx context.Context, v Instruction) error {
	path := "/transfers"
	switch v.Kind {
	case "ledger":
		path = "/ledgers"
	case "account":
		path = "/accounts"
	case "post", "void":
	case "linked":
		if !digits.MatchString(v.SecondAmount) {
			return ErrInvalid
		}
		fallthrough
	case "reserve", "transfer", "partial":
		if !digits.MatchString(v.Amount) {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	if v.Request == "" || v.Ledger < 65536 {
		return ErrInvalid
	}
	var echo Instruction
	if err := c.call(ctx, path, &v, &echo); err != nil {
		return err
	}
	if echo != v {
		return ErrUnknown
	}
	return nil
}
func (c *Client) Ledgers(ctx context.Context) ([]Definition, error) {
	var rows []Definition
	if err := c.call(ctx, "/ledgers", nil, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, ErrUnknown
	}
	return rows, nil
}

var whole = regexp.MustCompile("^(0|[1-9][0-9]{0,38})$")

func (c *Client) snapshot(ctx context.Context, path string, id uint32) (Snapshot, error) {
	var s Snapshot
	if err := c.call(ctx, fmt.Sprintf("/%s?ledger=%d", path, id), nil, &s); err != nil {
		return Snapshot{}, err
	}
	if s.Status != "matched" || s.Definition.Ledger != id || s.Definition.Scale != 7 || s.Definition.Asset == "" || s.Accounts == nil {
		return Snapshot{}, ErrUnknown
	}
	seen := map[string]bool{}
	for _, a := range s.Accounts {
		if a.Account == "" || seen[a.Account] || !whole.MatchString(a.DebitsPosted) || !whole.MatchString(a.CreditsPosted) || !whole.MatchString(a.DebitsPending) || !whole.MatchString(a.CreditsPending) {
			return Snapshot{}, ErrUnknown
		}
		seen[a.Account] = true
	}
	return s, nil
}
func (c *Client) Accounts(ctx context.Context, id uint32) (Snapshot, error) {
	return c.snapshot(ctx, "accounts", id)
}
func (c *Client) Reconcile(ctx context.Context, id uint32) (Snapshot, error) {
	return c.snapshot(ctx, "reconciliation", id)
}
func (c *Client) Statement(ctx context.Context, id uint32, offset, end int) (Page, error) {
	var p Page
	if err := c.page(ctx, "statements", id, offset, end, &p); err != nil {
		return Page{}, err
	}
	if p.Entries == nil || !paged(len(p.Entries), offset, end, p.Next, p.End) {
		return Page{}, ErrUnknown
	}
	for _, e := range p.Entries {
		if e.Ledger != id || e.Request == "" {
			return Page{}, ErrUnknown
		}
	}
	return p, nil
}

// Refusals lists refused instructions. Statement leaves them out, because they
// have no financial effect.
func (c *Client) Refusals(ctx context.Context, id uint32, offset, end int) (RefusalPage, error) {
	var p RefusalPage
	if err := c.page(ctx, "refusals", id, offset, end, &p); err != nil {
		return RefusalPage{}, err
	}
	if p.Entries == nil || !paged(len(p.Entries), offset, end, p.Next, p.End) {
		return RefusalPage{}, ErrUnknown
	}
	for _, e := range p.Entries {
		if e.Ledger != id || e.Request == "" || len(e.Codes) == 0 {
			return RefusalPage{}, ErrUnknown
		}
	}
	return p, nil
}
func (c *Client) page(ctx context.Context, path string, id uint32, offset, end int, out any) error {
	if offset < 0 || end < 0 || offset > end {
		return ErrInvalid
	}
	return c.call(ctx, fmt.Sprintf("/%s?ledger=%d&offset=%d&end=%d", path, id, offset, end), nil, out)
}
func paged(n, offset, end, next, last int) bool {
	return n <= 64 && next == offset+n && next <= last && (next != offset || next == last) && (end == 0 || last == end)
}
