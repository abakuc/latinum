// Command ledger runs a bounded, synthetic, Unix-socket-only financial host.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abakuc/latinum/internal/batch"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

type scope struct {
	Ledger uint32 `json:"ledger"`
	Asset  string `json:"asset"`
	Scale  int    `json:"scale"`
}

type grant struct {
	Tenant   string `json:"tenant"`
	Register bool   `json:"register"`
	Transfer bool   `json:"transfer"`
	Scope    *scope `json:"-"`
}
type server struct {
	grants  map[[32]byte]grant
	access  *authority
	batches *service
}

var unknown = errors.New("unknown")
var conflict = errors.New("conflict")
var mismatch = errors.New("mismatch")
var refused = errors.New("refused")

var name = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")
var unit = regexp.MustCompile("^[A-Z][A-Z0-9]{1,15}$")

func (s *server) grant(r *http.Request, token string, ok bool) (grant, bool) {
	if s.access != nil && ok {
		return s.access.check(r, token)
	}
	g, exists := s.grants[sha256.Sum256([]byte(token))]
	return g, exists
}

func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
func fail(w http.ResponseWriter, err error) {
	switch err {
	case conflict:
		respond(w, 409, "conflict")
	case mismatch:
		respond(w, 409, "mismatch")
	case refused:
		respond(w, 409, "refused")
	default:
		respond(w, 503, "unknown")
	}
}

func run() error {
	if len(os.Args) == 3 && os.Args[1] == "--consumer" {
		return consumer(os.Args[2])
	}
	if len(os.Args) != 3 {
		return errors.New("usage: ledger PRIVATE_DIRECTORY REPLICA_PORT")
	}
	dir := os.Args[1]
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0700 {
		return errors.New("private directory required")
	}
	port, err := strconv.ParseUint(os.Args[2], 10, 16)
	if err != nil || port == 0 {
		return errors.New("invalid port")
	}
	s := &server{grants: make(map[[32]byte]grant)}
	data, err := os.ReadFile(filepath.Join(dir, "access.json"))
	if err != nil {
		return err
	}
	if err = s.loadGrants(data); err != nil {
		return err
	}
	db, err := tb.NewClient(tb.ToUint128(7001), "127.0.0.1:"+strconv.Itoa(int(port)))
	if err != nil {
		return err
	}
	defer db.Close()
	s.batches = batches(db, false)
	listener, err := net.Listen("unix", filepath.Join(dir, "ledger.sock"))
	if err != nil {
		return err
	}
	defer listener.Close()
	return (&http.Server{Handler: s, ReadTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 4096}).Serve(listener)
}

func batches(db tb.Client, hourly bool) *service {
	return &service{store: batch.Remote{URL: "http://127.0.0.1:8888"}, engine: db, hourly: hourly, every: 24 * time.Hour}
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func (s *server) loadGrants(data []byte) error {
	var grants []struct {
		ScopeJSON json.RawMessage `json:"scope"`
		Token     string          `json:"token"`
		grant
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&grants) != nil || decoder.Decode(new(any)) != io.EOF || len(grants) == 0 {
		return errors.New("invalid access")
	}
	for _, g := range grants {
		h := sha256.Sum256([]byte(g.Token))
		if len(g.ScopeJSON) != 0 {
			var p scope
			d := json.NewDecoder(strings.NewReader(string(g.ScopeJSON)))
			d.DisallowUnknownFields()
			if d.Decode(&p) != nil || p.Ledger < 65536 || !unit.MatchString(p.Asset) || p.Scale != 7 {
				return errors.New("invalid ledger scope")
			}
			g.Scope = &p
		}
		if _, ok := s.grants[h]; ok || len(g.Token) < 32 || !name.MatchString(g.Token) || !name.MatchString(g.Tenant) {
			return errors.New("invalid grant")
		}
		s.grants[h] = g.grant
	}
	return nil
}
