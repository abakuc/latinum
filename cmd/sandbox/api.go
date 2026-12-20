package main

import (
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Only the local identity gateway can supply the session-derived scope.
// Never bind this handler to TCP. The private directory is the trust boundary.
func ledgerAPI(db *sql.DB) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ledger", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		scope := r.Header.Get("X-Scope")
		version, err := strconv.ParseInt(r.Header.Get("X-Revision"), 10, 64)
		if ledger(scope) == 0 || err != nil || version < 1 || r.URL.RawQuery != "" {
			w.WriteHeader(403)
			return
		}
		var data string
		err = db.QueryRowContext(r.Context(), `SELECT body FROM snapshots WHERE scope=? AND version=?
 AND version=(SELECT max(version) FROM events WHERE scope=?)`, scope, version, scope).Scan(&data)
		var s snapshot
		age := time.Now().UnixMilli()
		if err != nil || json.Unmarshal([]byte(data), &s) != nil || s.Scope != scope || s.Revision != version || s.AsOf > age || age-s.AsOf > 5000 || len(s.Evidence) != 64 || s.Evidence != s.digest() {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(data))
	})
	return mux
}
func serve(home string, db *sql.DB, worker *worker) (*http.Server, error) {
	path := filepath.Join(home, "ledger.sock")
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
		if err = os.Remove(path); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/", ledgerAPI(db))
	if worker.stream != nil {
		mux.HandleFunc("POST /accounts", worker.registrationAPI)
		mux.HandleFunc("POST /ledgers", worker.registrationAPI)
	}
	server := &http.Server{Handler: mux, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second}
	go server.Serve(l)
	return server, nil
}
