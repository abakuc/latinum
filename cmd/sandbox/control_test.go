package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/abakuc/latinum/approval"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// The PostgreSQL cases run only inside the postgres profile's namespace
// (local/profile.sh --compare), where the server listens on loopback.
func postgresProfile(t *testing.T) bool {
	return os.Getenv("LATINUM_CONTROL_PROFILE") == "1"
}

// gatewayTables stands in for comparison/control.mjs: one fresh control plane
// for a private directory, holding the directory and one event.
func gatewayTables(t *testing.T, home string, pg bool) {
	t.Helper()
	d, err := approval.Original()
	if err != nil {
		t.Fatal(err)
	}
	state, err := approval.Initial("north/gbp")
	if err != nil {
		t.Fatal(err)
	}
	state.Revision = 1
	directory, _ := json.Marshal(d)
	event, _ := json.Marshal(state)
	var db *sql.DB
	if pg {
		raw := make([]byte, 16)
		_, _ = rand.Read(raw)
		schema := "control_" + hex.EncodeToString(raw)
		admin, err := openPostgresAdmin()
		if err != nil {
			t.Fatal(err)
		}
		defer admin.Close()
		if _, err = admin.Exec("CREATE SCHEMA " + schema + `;
 CREATE TABLE ` + schema + `.events(scope text NOT NULL,version bigint NOT NULL,body text NOT NULL,PRIMARY KEY(scope,version));
 CREATE TABLE ` + schema + `.directory(id integer PRIMARY KEY CHECK(id=1),body text NOT NULL)`); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(home, "control-schema"), []byte(schema), 0600); err != nil {
			t.Fatal(err)
		}
		c, err := openPostgres(schema)
		if err != nil {
			t.Fatal(err)
		}
		db = c.db
		t.Setenv("LATINUM_CONTROL", "postgres")
	} else {
		if db, err = sql.Open("sqlite3", filepath.Join(home, "queue.db")); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("CREATE TABLE directory(id INTEGER, body TEXT); CREATE TABLE events(scope TEXT, version INTEGER, body TEXT)"); err != nil {
			t.Fatal(err)
		}
		t.Setenv("LATINUM_CONTROL", "sqlite")
	}
	defer db.Close()
	q := (&control{pg: pg}).q
	if _, err = db.Exec(q("INSERT INTO directory VALUES(1,?)"), string(directory)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(q("INSERT INTO events VALUES(?,?,?)"), state.Scope, state.Revision, string(event)); err != nil {
		t.Fatal(err)
	}
}

func openPostgresAdmin() (*sql.DB, error) { return connectPostgres("public") }

func journalRows(t *testing.T, home string) map[string]int {
	t.Helper()
	c, err := openControl(home)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rows, err := c.db.Query("SELECT phase, COUNT(*) FROM sends GROUP BY phase")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var phase string
		var n int
		if err = rows.Scan(&phase, &n); err != nil {
			t.Fatal(err)
		}
		out[phase] = n
	}
	return out
}

// crashChild runs the sender in a child process that kills itself at one point.
func crashChild(t *testing.T, home, at string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run", "^TestJournalCrash$", "-test.v")
	cmd.Env = append(os.Environ(), "LATINUM_CRASH_HOME="+home, "LATINUM_CRASH_AT="+at)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !errors.As(err, &exit) || !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Fatalf("child did not stop at %s: %v\n%s", at, err, out)
	}
	// The replica follows its parent through Pdeathsig; let it release the file.
	time.Sleep(500 * time.Millisecond)
}

// recover restarts the sender and stops it once the journal entry is confirmed.
// It returns the number of creates sent during recovery.
func recoverSender(t *testing.T, home, bin, wasm string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			time.Sleep(200 * time.Millisecond)
			c, err := openControl(home)
			if err != nil {
				continue
			}
			var n int
			_ = c.db.QueryRow("SELECT COUNT(*) FROM sends WHERE phase='confirmed'").Scan(&n)
			c.Close()
			if n == 1 {
				cancel()
			}
		}
	}()
	var mu sync.Mutex
	creates := 0
	err := run(ctx, home, bin, wasm, func(tb.Transfer) error {
		mu.Lock()
		creates++
		mu.Unlock()
		return nil
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	return creates
}

// Kill the sender between the uncertain entry and the send, and between the send
// and its result. Recovery must find the original IDs by lookup with no
// duplicate effect, and a missing replica with a populated journal must stop.
func TestJournalCrash(t *testing.T) {
	if home, at := os.Getenv("LATINUM_CRASH_HOME"), os.Getenv("LATINUM_CRASH_AT"); home != "" {
		kill := func() { _ = syscall.Kill(os.Getpid(), syscall.SIGKILL) }
		after := func(tb.Transfer) error { return nil }
		switch at {
		case "before-send":
			beforeSend = kill
		case "after-send":
			after = func(tb.Transfer) error { kill(); return nil }
		default:
			t.Fatal("unknown crash point")
		}
		_ = run(context.Background(), home, os.Getenv("LATINUM_TIGERBEETLE"), os.Getenv("LATINUM_WASM"), after)
		t.Fatal("sender survived its crash point")
	}
	bin, wasm := os.Getenv("LATINUM_TIGERBEETLE"), os.Getenv("LATINUM_WASM")
	if bin == "" || wasm == "" {
		t.Skip("requires LATINUM_TIGERBEETLE and LATINUM_WASM")
	}
	t.Setenv("LATINUM_PROFILE", "")
	pg := postgresProfile(t)
	for _, c := range []struct {
		at      string
		creates int
	}{{"before-send", 1}, {"after-send", 0}} {
		t.Run(c.at, func(t *testing.T) {
			home := t.TempDir()
			if err := os.Chmod(home, 0700); err != nil {
				t.Fatal(err)
			}
			gatewayTables(t, home, pg)
			crashChild(t, home, c.at)
			// The crash left exactly one uncertain entry and nothing confirmed.
			if got := journalRows(t, home); got["unknown"] != 1 || len(got) != 1 {
				t.Fatalf("journal after crash: %v", got)
			}
			if n := recoverSender(t, home, bin, wasm); n != c.creates {
				t.Fatalf("recovery sent %d creates, want %d", n, c.creates)
			}
			if got := journalRows(t, home); got["confirmed"] != 1 || len(got) != 1 {
				t.Fatalf("journal after recovery: %v", got)
			}
			// Without its replica, a populated journal refuses to start.
			if err := os.Remove(filepath.Join(home, "sandbox.tigerbeetle")); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err := run(ctx, home, bin, wasm, nil)
			if !errors.Is(err, mismatch) {
				t.Fatalf("missing replica accepted: %v", err)
			}
		})
	}
}

// The guarded writes of specs/postgres/README.md, raced on PostgreSQL. Each
// case also runs the unguarded statement as a negative control: it must let the
// fault through, so the guard, not the race timing, makes the difference.
func TestControlGuards(t *testing.T) {
	if !postgresProfile(t) {
		t.Skip("requires the postgres profile namespace")
	}
	home := t.TempDir()
	gatewayTables(t, home, true)
	c, err := openControl(home)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	race := func(n int, fn func(i int) bool) int {
		var wg sync.WaitGroup
		var mu sync.Mutex
		won := 0
		start := make(chan struct{})
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if fn(i) {
					mu.Lock()
					won++
					mu.Unlock()
				}
			}()
		}
		close(start)
		wg.Wait()
		return won
	}

	t.Run("journal entry", func(t *testing.T) {
		won := race(8, func(i int) bool {
			payload := "p"
			if i == 0 {
				payload = "changed"
			}
			phase, err := c.journal("t1", payload)
			return err == nil && phase == "unknown"
		})
		var rows int
		if err := c.db.QueryRow("SELECT COUNT(*) FROM sends WHERE id='t1'").Scan(&rows); err != nil || rows != 1 || won < 1 {
			t.Fatalf("rows %d, readers %d, %v", rows, won, err)
		}
	})

	t.Run("journal phase", func(t *testing.T) {
		if _, err := c.journal("t2", "p"); err != nil {
			t.Fatal(err)
		}
		if won := race(8, func(int) bool { return c.settle("t2", "p", "confirmed") == nil }); won != 1 {
			t.Fatalf("%d phase changes", won)
		}
		if err := c.settle("t2", "p", "refused"); !errors.Is(err, mismatch) {
			t.Fatal("terminal phase changed", err)
		}
		// Negative control: without the phase guard every writer succeeds.
		if _, err := c.journal("t3", "p"); err != nil {
			t.Fatal(err)
		}
		if won := race(8, func(int) bool {
			r, err := c.db.Exec("UPDATE sends SET phase='confirmed' WHERE id='t3' AND payload='p'")
			if err != nil {
				return false
			}
			n, err := r.RowsAffected()
			return err == nil && n == 1
		}); won < 2 {
			t.Fatalf("unguarded control: %d", won)
		}
	})

	t.Run("snapshot", func(t *testing.T) {
		if err := c.store("north/gbp", 5, "five"); err != nil {
			t.Fatal(err)
		}
		if err := c.store("north/gbp", 5, "five again"); err != nil {
			t.Fatal("refresh at the same version refused", err)
		}
		if err := c.store("north/gbp", 4, "four"); !errors.Is(err, mismatch) {
			t.Fatal("snapshot regressed", err)
		}
		won := race(8, func(i int) bool { return c.store("north/gbp", int64(6+i%2), "racing") == nil })
		var version int64
		if err := c.db.QueryRow("SELECT version FROM snapshots WHERE scope='north/gbp'").Scan(&version); err != nil || version != 7 || won < 1 {
			t.Fatalf("version %d after race, %d writes, %v", version, won, err)
		}
		// Negative control: an unguarded upsert regresses.
		if _, err := c.db.Exec("INSERT INTO snapshots(scope,version,body) VALUES('north/gbp',3,'three') ON CONFLICT(scope) DO UPDATE SET version=EXCLUDED.version,body=EXCLUDED.body"); err != nil {
			t.Fatal(err)
		}
		if err := c.db.QueryRow("SELECT version FROM snapshots WHERE scope='north/gbp'").Scan(&version); err != nil || version != 3 {
			t.Fatalf("unguarded control: %d %v", version, err)
		}
	})
}

// The refusal record works on both control-plane dialects: statuses are kept
// once, the phase moves only from unknown, and an unjournalled batch has none.
func TestRefusalRecord(t *testing.T) {
	dialects := []bool{false}
	if postgresProfile(t) {
		dialects = append(dialects, true)
	}
	for _, pg := range dialects {
		home := t.TempDir()
		gatewayTables(t, home, pg)
		c, err := openControl(home)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if _, ok, err := c.phase(ctx, "r1"); ok || err != nil {
			t.Fatal("unjournalled batch has a phase", pg, err)
		}
		if _, err = c.journal("r1", "p"); err != nil {
			t.Fatal(err)
		}
		if err = c.refuse("r1", "other", []string{"exceeds_credits"}); !errors.Is(err, mismatch) {
			t.Fatal("refusal of a different payload recorded", pg, err)
		}
		if _, err = c.codes(ctx, "r1"); err == nil {
			t.Fatal("refused phase change recorded statuses", pg)
		}
		if err = c.refuse("r1", "p", []string{"exceeds_credits", "linked_event_failed"}); err != nil {
			t.Fatal(pg, err)
		}
		if err = c.refuse("r1", "p", []string{"id_already_failed"}); !errors.Is(err, mismatch) {
			t.Fatal("terminal phase changed", pg, err)
		}
		phase, ok, err := c.phase(ctx, "r1")
		codes, cerr := c.codes(ctx, "r1")
		if err != nil || cerr != nil || !ok || phase != "refused" || len(codes) != 2 || codes[0] != "exceeds_credits" || codes[1] != "linked_event_failed" {
			t.Fatal("refusal record", pg, phase, codes, err, cerr)
		}
		if _, err = c.journal("r2", "p"); err != nil {
			t.Fatal(err)
		}
		if err = c.settle("r2", "p", "confirmed"); err != nil {
			t.Fatal(err)
		}
		if err = c.refuse("r2", "p", []string{"exceeds_credits"}); !errors.Is(err, mismatch) {
			t.Fatal("confirmed batch recorded as refused", pg, err)
		}
		c.Close()
	}
}
