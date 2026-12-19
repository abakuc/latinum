// Command sandbox owns one private synthetic replica and the release consumer.
// It accepts no account, address or transfer parameters.
package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"github.com/abakuc/latinum/approval"
	"github.com/abakuc/latinum/internal/cdc"
	_ "github.com/mattn/go-sqlite3"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

func run(ctx context.Context, home, bin, wasm string, afterSend func(tb.Transfer) error) error {
	info, err := os.Stat(home)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("private directory required")
	}
	dbpath := filepath.Join(home, "queue.db")
	file := filepath.Join(home, "sandbox.tigerbeetle")
	u := url.URL{Scheme: "file", Path: dbpath}
	db, err := sql.Open("sqlite3", u.String()+"?mode=rw&_busy_timeout=4000&_synchronous=FULL")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS sends(id TEXT PRIMARY KEY,payload TEXT NOT NULL,phase TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS snapshots(scope TEXT PRIMARY KEY,version INTEGER NOT NULL,body TEXT NOT NULL);
 DELETE FROM snapshots;`)
	if err != nil {
		return err
	}
	if _, err = os.Stat(file); os.IsNotExist(err) {
		var count int
		if err = db.QueryRow("SELECT COUNT(*) FROM sends").Scan(&count); err != nil || count != 0 {
			return mismatch
		}
		if err = exec.CommandContext(ctx, bin, "format", "--cluster=7001", "--replica=0", "--replica-count=1", "--development", file).Run(); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	// TigerBeetle calls are synchronous. Keep the replica available for an
	// in-flight exact lookup until the client closes. The deferred kill and
	// wait below own normal cleanup. Pdeathsig covers abrupt parent death.
	replica := exec.Command(bin, "start", "--addresses=127.0.0.1:0", "--development", file)
	replica.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	pipe, err := replica.StderrPipe()
	if err != nil {
		return err
	}
	if err = replica.Start(); err != nil {
		return err
	}
	defer func() { _ = replica.Process.Kill(); _ = replica.Wait() }()
	addresses := make(chan string, 1)
	go func() {
		defer close(addresses)
		scan := bufio.NewScanner(pipe)
		re := regexp.MustCompile(`cluster=7001: listening on (127\.0\.0\.1:[0-9]+)$`)
		for scan.Scan() {
			if m := re.FindStringSubmatch(scan.Text()); m != nil {
				addresses <- m[1]
			}
		}
	}()
	var addr string
	select {
	case addr = <-addresses:
		if addr == "" {
			return fmt.Errorf("replica stopped before readiness")
		}
	case <-time.After(30 * time.Second):
		return fmt.Errorf("readiness timeout")
	case <-ctx.Done():
		return ctx.Err()
	}
	client, err := tb.NewClient(id(7001), addr)
	if err != nil {
		return err
	}
	defer client.Close()
	module, err := os.ReadFile(wasm)
	if err != nil {
		return err
	}
	var body string
	var directory approval.Directory
	if err = db.QueryRow("SELECT body FROM directory WHERE id=1").Scan(&body); err != nil {
		return err
	}
	if err = json.Unmarshal([]byte(body), &directory); err != nil {
		return err
	}
	engine, err := approval.NewWithDirectory(ctx, module, directory)
	if err != nil {
		return err
	}
	defer engine.Close(ctx)
	w := worker{directory: directory, db: db, client: client, engine: engine, afterSend: afterSend}
	var scopes []string
	for _, workspace := range directory.Workspaces {
		scopes = append(scopes, workspace.Scope)
	}
	for _, scope := range scopes {
		_, rows, err := chart(scope, directory.Chart(scope))
		if err != nil {
			return err
		}
		if _, err = client.CreateAccounts(rows); err != nil {
			return err
		}
	}
	var failed <-chan error
	if profile := os.Getenv("LATINUM_PROFILE"); profile != "" {
		mapping := map[uint32]string{}
		for _, scope := range scopes {
			mapping[ledger(scope)] = scope
		}
		stream, err := cdc.Start(ctx, profile, bin, addr, client, mapping)
		if err != nil {
			return err
		}
		defer stream.Close()
		w.stream = stream
		failed = stream.Failure
	}
	server, err := serve(home, db)
	if err != nil {
		return err
	}
	defer server.Close()
	fmt.Println("sandbox ready")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		for _, scope := range scopes {
			if ctx.Err() != nil {
				return nil
			}
			if err = w.sync(ctx, scope); err != nil {
				_, _ = db.Exec("DELETE FROM snapshots WHERE scope=?", scope)
				log.Printf("%s reconciliation incomplete: %v", scope, err)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-addresses:
			return fmt.Errorf("replica stopped")
		case err := <-failed:
			return err
		case <-ticker.C:
		}
	}
}
func main() {
	if len(os.Args) != 4 {
		log.Fatal("sandbox PRIVATE_DIRECTORY TIGERBEETLE WASM")
	}
	syscall.Umask(0077)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	home, err := filepath.Abs(os.Args[1])
	if err == nil {
		err = run(ctx, home, os.Args[2], os.Args[3], nil)
	}
	if err != nil {
		log.Fatal(err)
	}
}
