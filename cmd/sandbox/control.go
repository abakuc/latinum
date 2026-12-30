package main

// Control-plane storage for the sender: the journal (sends), reconciled snapshots
// and the gateway's events and directory. SQLite in queue.db on every profile
// except postgres, where the same tables live in the private directory's schema
// (specs/postgres/README.md). The two dialects differ only in their SQL.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

type control struct {
	db *sql.DB
	pg bool
}

var schemaName = regexp.MustCompile(`^control_[a-f0-9]{32}$`)

// usePostgres follows the profile. LATINUM_CONTROL selects the store alone, for
// tests that run the sender without a broker.
func usePostgres() bool {
	if v := os.Getenv("LATINUM_CONTROL"); v != "" {
		return v == "postgres"
	}
	return os.Getenv("LATINUM_PROFILE") == "postgres"
}

// openControl keeps queue.db unless the profile is postgres. PostgreSQL is
// reached only on the fixed loopback address inside the run's namespace, so no
// configured or remote server can be dialled.
func openControl(home string) (*control, error) {
	if !usePostgres() {
		u := url.URL{Scheme: "file", Path: filepath.Join(home, "queue.db")}
		db, err := sql.Open("sqlite3", u.String()+"?mode=rw&_busy_timeout=4000&_synchronous=FULL")
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
		c := &control{db: db}
		if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS sends(id TEXT PRIMARY KEY,payload TEXT NOT NULL,phase TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS snapshots(scope TEXT PRIMARY KEY,version INTEGER NOT NULL,body TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS refusals(id TEXT PRIMARY KEY,codes TEXT NOT NULL);
 DELETE FROM snapshots;`); err != nil {
			db.Close()
			return nil, err
		}
		return c, nil
	}
	raw, err := os.ReadFile(filepath.Join(home, "control-schema"))
	if err != nil || !schemaName.Match(raw) {
		return nil, fmt.Errorf("control schema missing")
	}
	return openPostgres(string(raw))
}

// connectPostgres dials the fixed loopback server and refuses one that relaxes
// durable commits.
func connectPostgres(searchPath string) (*sql.DB, error) {
	config, err := pgx.ParseConfig("host=127.0.0.1 port=5432 user=fixture password=fixture dbname=latinum sslmode=disable connect_timeout=5")
	if err != nil {
		return nil, err
	}
	config.RuntimeParams["search_path"] = searchPath
	config.RuntimeParams["statement_timeout"] = "5000"
	db := stdlib.OpenDB(*config)
	db.SetMaxOpenConns(4)
	for _, s := range [][2]string{{"fsync", "on"}, {"full_page_writes", "on"}, {"synchronous_commit", "on"}, {"default_transaction_isolation", "read committed"}} {
		var v string
		if err = db.QueryRow("SELECT current_setting($1)", s[0]).Scan(&v); err != nil || v != s[1] {
			db.Close()
			return nil, fmt.Errorf("postgres %s must be %s", s[0], s[1])
		}
	}
	return db, nil
}

func openPostgres(schema string) (*control, error) {
	if !schemaName.MatchString(schema) {
		return nil, fmt.Errorf("invalid control schema")
	}
	db, err := connectPostgres(schema)
	if err != nil {
		return nil, err
	}
	c := &control{db: db, pg: true}
	// The gateway creates the schema with its own tables before the sender starts.
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS sends(id text PRIMARY KEY,payload text NOT NULL,phase text NOT NULL);
 CREATE TABLE IF NOT EXISTS snapshots(scope text PRIMARY KEY,version bigint NOT NULL,body text NOT NULL);
 CREATE TABLE IF NOT EXISTS refusals(id text PRIMARY KEY,codes text NOT NULL);
 DELETE FROM snapshots;`); err != nil {
		db.Close()
		return nil, err
	}
	return c, nil
}

func (c *control) Close() error { return c.db.Close() }

// q numbers SQLite placeholders for PostgreSQL.
func (c *control) q(query string) string {
	if !c.pg {
		return query
	}
	var b strings.Builder
	n := 0
	for _, r := range query {
		if r == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// journal records an uncertain entry unless one exists, then reads it back.
// Insert-only: a changed payload under the same ID finds no row.
func (c *control) journal(token, payload string) (string, error) {
	insert := "INSERT OR IGNORE INTO sends(id,payload,phase) VALUES(?,?,'unknown')"
	if c.pg {
		insert = "INSERT INTO sends(id,payload,phase) VALUES($1,$2,'unknown') ON CONFLICT DO NOTHING"
	}
	if _, err := c.db.Exec(insert, token, payload); err != nil {
		return "", err
	}
	var phase string
	err := c.db.QueryRow(c.q("SELECT phase FROM sends WHERE id=? AND payload=?"), token, payload).Scan(&phase)
	return phase, err
}

// settle moves an uncertain entry to a terminal phase. The guard is in the WHERE
// clause, so a concurrent change leaves no row and is refused.
func (c *control) settle(token, payload, phase string) error {
	r, err := c.db.Exec(c.q("UPDATE sends SET phase=? WHERE id=? AND payload=? AND phase='unknown'"), phase, token, payload)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil || n != 1 {
		return mismatch
	}
	return nil
}

func (c *control) sends() (int, error) {
	var count int
	err := c.db.QueryRow("SELECT COUNT(*) FROM sends").Scan(&count)
	return count, err
}

func (c *control) directory() (string, error) {
	var body string
	err := c.db.QueryRow("SELECT body FROM directory WHERE id=1").Scan(&body)
	return body, err
}

func (c *control) latest(ctx context.Context, scope string) (int64, string, error) {
	var version int64
	var body string
	err := c.db.QueryRowContext(ctx, c.q("SELECT version,body FROM events WHERE scope=? ORDER BY version DESC LIMIT 1"), scope).Scan(&version, &body)
	return version, body, err
}

// store refreshes a scope's snapshot. On PostgreSQL a lower version is refused,
// so a snapshot never regresses; the same version may be refreshed.
func (c *control) store(scope string, version int64, body string) error {
	if !c.pg {
		_, err := c.db.Exec("INSERT OR REPLACE INTO snapshots(scope,version,body) VALUES(?,?,?)", scope, version, body)
		return err
	}
	r, err := c.db.Exec(`INSERT INTO snapshots(scope,version,body) VALUES($1,$2,$3)
 ON CONFLICT(scope) DO UPDATE SET version=EXCLUDED.version,body=EXCLUDED.body WHERE snapshots.version<=EXCLUDED.version`, scope, version, body)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil || n != 1 {
		return mismatch
	}
	return nil
}

func (c *control) withdraw(scope string) error {
	_, err := c.db.Exec(c.q("DELETE FROM snapshots WHERE scope=?"), scope)
	return err
}

// snapshot returns the stored body only at the scope's latest event version.
func (c *control) snapshot(ctx context.Context, scope string, version int64) (string, error) {
	var data string
	err := c.db.QueryRowContext(ctx, c.q(`SELECT body FROM snapshots WHERE scope=? AND version=?
 AND version=(SELECT max(version) FROM events WHERE scope=?)`), scope, version, scope).Scan(&data)
	return data, err
}

// refuse moves an uncertain entry to refused and records the refusal statuses in
// one transaction, so a refused phase change records nothing.
func (c *control) refuse(token, payload string, codes []string) error {
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := tx.Exec(c.q("UPDATE sends SET phase='refused' WHERE id=? AND payload=? AND phase='unknown'"), token, payload)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil || n != 1 {
		return mismatch
	}
	if _, err = tx.Exec(c.q("INSERT INTO refusals(id,codes) VALUES(?,?)"), token, strings.Join(codes, ",")); err != nil {
		return err
	}
	return tx.Commit()
}

// phase reads a batch's journal phase. A batch never journalled has none.
func (c *control) phase(ctx context.Context, token string) (string, bool, error) {
	var phase string
	err := c.db.QueryRowContext(ctx, c.q("SELECT phase FROM sends WHERE id=?"), token).Scan(&phase)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return phase, err == nil, err
}

// codes reads the refusal statuses recorded for a refused batch.
func (c *control) codes(ctx context.Context, token string) ([]string, error) {
	var codes string
	if err := c.db.QueryRowContext(ctx, c.q("SELECT codes FROM refusals WHERE id=?"), token).Scan(&codes); err != nil {
		return nil, err
	}
	if codes == "" {
		return nil, mismatch
	}
	return strings.Split(codes, ","), nil
}
