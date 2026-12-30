package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/abakuc/latinum/approval"
	"github.com/abakuc/latinum/domains/escrow"
	"github.com/abakuc/latinum/internal/cdc"
	amqp "github.com/rabbitmq/amqp091-go"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// startReplica starts a disposable single-replica ledger on file, formatting it
// first when it does not exist, as run does. It returns the client and address.
func startReplica(t *testing.T, bin, file string) (tb.Client, string) {
	t.Helper()
	if _, err := os.Stat(file); os.IsNotExist(err) {
		if out, err := exec.Command(bin, "format", "--cluster=7001", "--replica=0", "--replica-count=1", "--development", file).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	replica := exec.Command(bin, "start", "--addresses=127.0.0.1:0", "--development", file)
	replica.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	pipe, err := replica.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = replica.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = replica.Process.Kill(); _ = replica.Wait() })
	addresses := make(chan string, 1)
	go func() {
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
	case <-time.After(30 * time.Second):
		t.Fatal("replica readiness timeout")
	}
	client, err := tb.NewClient(id(7001), addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client, addr
}

func tigerbeetle(t *testing.T) string {
	bin := os.Getenv("LATINUM_TIGERBEETLE")
	if bin == "" && os.Getenv("LATINUM_TOOLS") != "" {
		bin = filepath.Join(os.Getenv("LATINUM_TOOLS"), "tigerbeetle")
	}
	if bin == "" {
		t.Skip("requires a disposable TigerBeetle binary")
	}
	return bin
}

// #102 on a real disposable ledger: a pending hold leaves too little in the
// escrow account, so the ledger refuses release "one" with exceeds_credits. The
// hold is voided, an administrator closes "one", and release "two" settles.
// Authoritative counters are compared before and after the refusal. The
// control store is PostgreSQL in the postgres profile and SQLite otherwise.
func TestRefusalLedger(t *testing.T) {
	refusalLedger(t, tigerbeetle(t), "")
}

// The same refusal with the provider event feed running: the TigerBeetle CDC
// bridge publishes to the profile's broker and the consumer stores each
// projection in the profile's store (local/profile.sh --compare, every
// profile). Every lane must reach the same profile-neutral result.
func TestRefusalProvider(t *testing.T) {
	profile := os.Getenv("LATINUM_REFUSAL_PROFILE")
	if profile == "" {
		t.Skip("provider profile only")
	}
	refusalLedger(t, tigerbeetle(t), profile)
}

func refusalLedger(t *testing.T, bin, profile string) {
	e, s := releasedPair(t)
	t.Setenv("LATINUM_PROFILE", "")
	ctx := context.Background()
	home := t.TempDir()
	if err := os.Chmod(home, 0700); err != nil {
		t.Fatal(err)
	}
	gatewayTables(t, home, postgresProfile(t))
	c, err := openControl(home)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	put := func(v approval.State) {
		body, _ := json.Marshal(v)
		if _, err := c.db.Exec(c.q("INSERT INTO events VALUES(?,?,?)"), v.Scope, v.Revision, string(body)); err != nil {
			t.Fatal(err)
		}
	}
	client, addr := startReplica(t, bin, filepath.Join(t.TempDir(), "refusal.tigerbeetle"))
	_, rows, err := chart(s.Scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.CreateAccounts(rows); err != nil {
		t.Fatal(err)
	}
	w := &worker{db: c, client: client, engine: e}
	if profile != "" {
		stream, err := cdc.Start(ctx, profile, bin, addr, client, map[uint32]string{ledger(s.Scope): s.Scope})
		if err != nil {
			t.Fatal("provider stream", err)
		}
		defer stream.Close()
		w.stream = stream
	}
	// With the feed running, a settlement is verified only once its projection
	// is stored, which may lag the ledger. Retry until it is, or fail.
	reconcile := func(v approval.State) (snapshot, error) {
		deadline := time.Now().Add(60 * time.Second)
		for {
			snap, err := w.reconcile(ctx, v)
			if err == nil || w.stream == nil || errors.Is(err, mismatch) || time.Now().After(deadline) {
				return snap, err
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	empty, _ := approval.Initial(s.Scope)
	if _, err = reconcile(empty); err != nil {
		t.Fatal("seed", err)
	}
	ids := make([]tb.Uint128, len(rows))
	for i, a := range rows {
		ids[i] = a.ID
	}
	counters := func() []tb.Account {
		got, err := client.LookupAccounts(ids)
		if err != nil || len(got) != len(ids) {
			t.Fatal(err)
		}
		for i := range got {
			got[i].Timestamp = 0
		}
		return got
	}
	before := counters()
	a := accounts(ledger(s.Scope))
	funding := before[escrow.Held].CreditsPosted.BigInt().Uint64()
	drain := tb.Transfer{ID: id(9000001), DebitAccountID: a[escrow.Held].ID, CreditAccountID: a[escrow.Funding].ID, Amount: id(funding - 2999), Ledger: ledger(s.Scope), Code: 9, Flags: tb.TransferFlags{Pending: true}.ToUint16()}
	if res, err := client.CreateTransfers([]tb.Transfer{drain}); err != nil || res[0].Status != tb.TransferCreated {
		t.Fatal("drain", res, err)
	}
	put(s)
	if _, err = w.reconcile(ctx, s); !errors.Is(err, mismatch) {
		t.Fatal("refusal not failed closed", err)
	}
	hold, post := fields(s.Scope, s.Items[0])
	phase, _, _ := c.phase(ctx, hold.ID.BigInt().String())
	codes, _ := c.codes(ctx, hold.ID.BigInt().String())
	if phase != "refused" || len(codes) != 1 || codes[0] != "exceeds_credits" {
		t.Fatal("refusal record", phase, codes)
	}
	second, secondPost := fields(s.Scope, s.Items[1])
	if _, journalled, _ := c.phase(ctx, second.ID.BigInt().String()); journalled {
		t.Fatal("later release journalled past a refusal")
	}
	void := drain
	void.ID, void.PendingID, void.Flags = id(9000002), drain.ID, tb.TransferFlags{VoidPendingTransfer: true}.ToUint16()
	if res, err := client.CreateTransfers([]tb.Transfer{void}); err != nil || res[0].Status != tb.TransferCreated {
		t.Fatal("void", res, err)
	}
	// The refusal posted nothing and left nothing pending.
	for i, row := range counters() {
		if row != before[i] {
			t.Fatal("refusal changed authoritative counters", row, before[i])
		}
	}
	// The refused ID is burnt: the ledger never accepts it again.
	if res, err := client.CreateTransfers([]tb.Transfer{hold}); err != nil || res[0].Status != tb.TransferIDAlreadyFailed {
		t.Fatal("refused ID accepted again", res, err)
	}
	facts, err := w.facts(ctx, s.Scope, s.Revision, "one")
	if err != nil || !facts.Journal || !facts.Definite || !facts.Absent {
		t.Fatal("host facts", facts, err)
	}
	closed, err := e.Transition(ctx, s, approval.Actor{Person: "owner", Scope: s.Scope, Generation: s.Generation}, approval.Command{Action: "close", ID: "one", Seal: s.Items[0].Seal}, 123457, approval.Evidence{Refusal: &facts})
	if err != nil {
		t.Fatal("close", err)
	}
	put(closed)
	snap, err := reconcile(closed)
	if err != nil {
		t.Fatal("closed refusal still blocks the scope", err)
	}
	if snap.Received != "3000" || snap.Debits != snap.Credits || len(snap.History) != 2 || snap.History[0].Status != "refused" {
		t.Fatal("snapshot", snap.Received, snap.Debits, snap.Credits, snap.History)
	}
	if got, err := client.LookupTransfers([]tb.Uint128{hold.ID, post.ID}); err != nil || len(got) != 0 {
		t.Fatal("closed refusal exists in the ledger", got, err)
	}
	after := counters()
	if after[escrow.Held].DebitsPosted.BigInt().Uint64() != 3000 || after[escrow.Beneficiary].CreditsPosted.BigInt().Uint64() != 3000 || after[escrow.Held].DebitsPending != id(0) {
		t.Fatal("later release did not settle exactly once", after)
	}
	if w.stream == nil {
		return
	}
	// The provider holds a verified projection of the later release and none
	// of the refused one, whose IDs the ledger never accepted.
	for _, x := range []tb.Transfer{hold, post} {
		if r := w.stream.Receipt(x.ID.BigInt().String()); r != "" {
			t.Fatal("refused release projected", r)
		}
	}
	for _, x := range []tb.Transfer{second, secondPost} {
		if r := snap.Receipts[x.ID.BigInt().String()]; r == "" {
			t.Fatal("later release has no provider receipt", x.ID.BigInt().String())
		}
	}
	feedDrained(t, w.stream, drain.ID, void.ID)
	statuses := []string{}
	for _, h := range snap.History {
		statuses = append(statuses, h.Operation+":"+h.Status+":"+h.Amount)
	}
	neutral, _ := json.Marshal(map[string]any{"codes": codes, "facts": facts, "history": statuses, "received": snap.Received, "debits": snap.Debits, "credits": snap.Credits, "receipts": len(snap.Receipts)})
	t.Logf("refusal comparison profile=%s result=%s digest=sha256:%x", profile, neutral, sha256.Sum256(neutral))
}

// feedDrained waits until the consumer has stored the drain's projection, then
// takes the void's delivery off the dead-letter queue. The consumer projects
// only the kinds the sender writes; a void has its own CDC type, so it is
// refused as a mismatch, quarantined and dead-lettered (internal/cdc). Both
// queues must then be empty, so later stages start from a clean broker.
func feedDrained(t *testing.T, stream *cdc.Stream, drain, void tb.Uint128) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for stream.Receipt(drain.BigInt().String()) == "" {
		if time.Now().After(deadline) {
			t.Fatal("drain never projected")
		}
		time.Sleep(100 * time.Millisecond)
	}
	conn, err := amqp.Dial("amqp://fixture:fixture@127.0.0.1:5672/")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	const projection = "latinum.connected.projection"
	var d amqp.Delivery
	for ok := false; !ok; {
		if d, ok, err = ch.Get(projection+".dlq", false); err != nil {
			t.Fatal(err)
		}
		if !ok && time.Now().After(deadline) {
			t.Fatal("void never dead-lettered")
		}
		if !ok {
			time.Sleep(100 * time.Millisecond)
		}
	}
	var e struct {
		Type     string
		Transfer struct{ ID json.Number }
	}
	if json.Unmarshal(d.Body, &e) != nil || e.Type != "two_phase_voided" || e.Transfer.ID.String() != void.BigInt().String() || d.Headers["x-death"] == nil {
		t.Fatal("unexpected dead letter", string(d.Body))
	}
	if err = d.Ack(false); err != nil {
		t.Fatal(err)
	}
	if r := stream.Receipt(void.BigInt().String()); r != "" {
		t.Fatal("void projected", r)
	}
	for _, name := range []string{projection, projection + ".dlq"} {
		q, err := ch.QueueDeclarePassive(name, true, false, false, false, nil)
		if err != nil || q.Messages != 0 {
			t.Fatal("queue not empty", name, q.Messages, err)
		}
	}
	t.Log("provider feed drained: void dead-lettered as a mismatch and acknowledged; both queues empty")
}

// TestRefusalFixture is a helper for comparison/refusal.cjs, never a check on
// its own. With the sandbox stopped it opens the sandbox's replica file and
// either drains the scope's escrow account with a pending hold, leaving
// LATINUM_REFUSAL_LEAVE units available, or voids that hold.
func TestRefusalFixture(t *testing.T) {
	action := os.Getenv("LATINUM_REFUSAL_FIXTURE")
	if action == "" {
		t.Skip("browser refusal helper only")
	}
	file := filepath.Join(os.Getenv("LATINUM_REFUSAL_HOME"), "sandbox.tigerbeetle")
	if _, err := os.Stat(file); err != nil {
		t.Fatal("sandbox replica", err)
	}
	scope := os.Getenv("LATINUM_REFUSAL_SCOPE")
	l := ledger(scope)
	if l == 0 {
		t.Fatal("unknown scope", scope)
	}
	client, _ := startReplica(t, tigerbeetle(t), file)
	a := accounts(l)
	drain := tb.Transfer{ID: id(9000001), DebitAccountID: a[escrow.Held].ID, CreditAccountID: a[escrow.Funding].ID, Ledger: l, Code: 9, Flags: tb.TransferFlags{Pending: true}.ToUint16()}
	switch action {
	case "drain":
		leave, err := strconv.ParseUint(os.Getenv("LATINUM_REFUSAL_LEAVE"), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		got, err := client.LookupAccounts([]tb.Uint128{a[escrow.Held].ID})
		if err != nil || len(got) != 1 {
			t.Fatal("escrow account", got, err)
		}
		held := got[0]
		available := held.CreditsPosted.BigInt().Uint64() - held.DebitsPosted.BigInt().Uint64() - held.DebitsPending.BigInt().Uint64()
		if available <= leave {
			t.Fatal("nothing to drain", available, leave)
		}
		drain.Amount = id(available - leave)
	case "void":
		drain.ID, drain.PendingID, drain.Flags = id(9000002), id(9000001), tb.TransferFlags{VoidPendingTransfer: true}.ToUint16()
		drain.DebitAccountID, drain.CreditAccountID = tb.Uint128{}, tb.Uint128{}
	default:
		t.Fatal("unknown action", action)
	}
	res, err := client.CreateTransfers([]tb.Transfer{drain})
	if err != nil || len(res) != 1 || res[0].Status != tb.TransferCreated {
		t.Fatal(action, res, err)
	}
	fmt.Println("refusal fixture", action, "done")
}
