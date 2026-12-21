package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abakuc/latinum/approval"
	"github.com/abakuc/latinum/domains/escrow"
	"github.com/abakuc/latinum/internal/asset"
	"github.com/abakuc/latinum/internal/book"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

type profileStore struct{}

var profileHTTP = &http.Client{Transport: &http.Transport{}, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (profileStore) call(ctx context.Context, path string, args ...string) (string, error) {
	data, _ := json.Marshal(args)
	req, err := http.NewRequestWithContext(ctx, "POST", "http://127.0.0.1:8888/"+path, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	res, err := profileHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	data, err = io.ReadAll(io.LimitReader(res.Body, 4097))
	if err != nil || res.StatusCode != 200 || len(data) > 4096 {
		return "", errors.New("profile store unavailable")
	}
	return string(data), nil
}
func (s profileStore) read(ctx context.Context, k string) (string, error) {
	return s.call(ctx, "lookup", k, "")
}
func (s profileStore) insert(ctx context.Context, k, v, identity, slot string) error {
	result, err := s.call(ctx, "commit", k, v, identity, slot)
	if err != nil {
		return err
	}
	if result != "created" && result != "duplicate" {
		return mismatch
	}
	return nil
}

var requestID = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")
var currencyCode = regexp.MustCompile("^[A-Z]{3}$")

// Decode an exact object of string fields. Reject duplicate JSON members too.
func parseRegistration(body io.Reader, tenant string, account bool) (registration, []tb.Account, bool) {
	var r registration
	dec := json.NewDecoder(body)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return r, nil, false
	}
	fields := map[string]string{}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return r, nil, false
		}
		v, err := dec.Token()
		value, ok := v.(string)
		if err != nil || !ok || value == "" {
			return r, nil, false
		}
		name, ok := k.(string)
		if !ok || fields[name] != "" {
			return r, nil, false
		}
		fields[name] = value
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return r, nil, false
	}
	if !requestID.MatchString(fields["requestId"]) || !currencyCode.MatchString(fields["currency"]) {
		return r, nil, false
	}
	scope := tenant + "/" + strings.ToLower(fields["currency"]) + "7"
	l := asset.For(scope)
	if l.ID == 0 {
		return r, nil, false
	}
	r = registration{fields["requestId"], scope, l.Currency, l.Scale, l.ID, nil}
	if !account {
		return r, accounts(l.ID), len(fields) == 2
	}
	if len(fields) != 5 || fields["ledger"] != decimal(uint64(l.ID)) {
		return r, nil, false
	}
	names, rows, err := chart(scope, book.Chart{fields["address"]: fields["type"]})
	if err != nil {
		return r, nil, false
	}
	r.Account = &names[escrow.ReservedCount]
	rows[escrow.ReservedCount].UserData128 = key(scope, r.Account.Address, r.Account.Kind)
	return r, rows[escrow.ReservedCount:], true
}

func (w *worker) registrationAPI(out http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	scope := req.Header.Get("X-Scope")
	person := req.Header.Get("X-Person")
	tenant, _, _ := strings.Cut(scope, "/")
	version, _ := strconv.ParseInt(req.Header.Get("X-Revision"), 10, 64)
	until, _ := strconv.ParseInt(req.Header.Get("X-Until"), 10, 64)
	current := func() bool {
		if version < 1 || !w.directory.Registrar(scope, person) || ctx.Err() != nil {
			return false
		}
		var raw string
		var state approval.State
		err := w.db.QueryRowContext(ctx, "SELECT body FROM events WHERE scope=? ORDER BY version DESC LIMIT 1", scope).Scan(&raw)
		return err == nil && json.Unmarshal([]byte(raw), &state) == nil && state.Enabled && state.Scope == scope && state.Revision == version && time.Now().UnixMilli() < until
	}
	if !current() {
		out.WriteHeader(403)
		return
	}
	r, rows, ok := parseRegistration(http.MaxBytesReader(out, req.Body, 2048), tenant, req.URL.Path == "/accounts")
	if !ok || req.URL.RawQuery != "" {
		out.WriteHeader(400)
		return
	}
	for _, ws := range w.directory.Workspaces {
		if ws.Scope == r.Scope {
			out.WriteHeader(409)
			return
		}
	}
	s := registrar{profileStore{}, w.client, w.engine.CheckDirectory, current}
	status := s.register(ctx, tenant, r, rows)
	if !current() {
		status = 403
	}
	if status != 200 {
		out.WriteHeader(status)
		return
	}
	out.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(out).Encode(r)
}
