// Command terminal exchanges one short-lived browser pairing code for a
// read-only snapshot. It cannot send commands or choose a ledger endpoint.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/abakuc/latinum/internal/asset"
	"golang.org/x/term"
)

type row struct {
	Postings                                                     []struct{ Debit, Credit, Amount, ReservationID, SettlementID string }
	Operation, Payee, Amount, Reservation, Settlement, Timestamp string
}
type snapshot struct {
	Domain                               string
	Organisation, Currency               string
	Scale                                uint8
	Scope, Available, Received, Evidence string
	AsOf, Revision                       int64
	History                              []row
}

var invalid = errors.New("incomplete or expired snapshot")

func read(code string) (snapshot, error) {
	var s snapshot
	if !regexp.MustCompile("^[A-Za-z0-9_-]{43}$").MatchString(code) {
		return s, invalid
	}
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return invalid }}
	req, _ := http.NewRequest("GET", "http://127.0.0.1:8791/ledger", nil)
	req.Host = "localhost:8791"
	req.Header.Set("Authorization", "Bearer "+code)
	resp, err := client.Do(req)
	if err != nil {
		return s, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return s, invalid
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1048577))
	if err != nil || len(b) > 1048576 || json.Unmarshal(b, &s) != nil {
		return s, invalid
	}
	if len(s.Domain) > 32768 || strings.IndexFunc(s.Domain, func(r rune) bool { return r != '\n' && (r < 32 || r > 126) }) >= 0 {
		return s, invalid
	}
	age := time.Now().UnixMilli() - s.AsOf
	decimal := regexp.MustCompile("^(0|[1-9][0-9]{0,38})$")
	unit := asset.For(s.Scope)
	if s.Organisation == "" || len(s.Organisation) > 64 || strings.IndexFunc(s.Organisation, unicode.IsControl) >= 0 {
		return s, invalid
	}
	if age < 0 || age > 6000 || s.Revision < 1 || unit.ID == 0 || unit.Scale != s.Scale || unit.Currency != s.Currency || !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(s.Evidence) || !decimal.MatchString(s.Available) || !decimal.MatchString(s.Received) || s.History == nil {
		return s, invalid
	}
	address := regexp.MustCompile("^[a-z][a-z0-9:-]{0,63}$")
	for _, r := range s.History {
		if len(r.Postings) == 0 || len(r.Postings) > 16 {
			return s, invalid
		}
		for _, p := range r.Postings {
			if !address.MatchString(p.Debit) || !address.MatchString(p.Credit) || !decimal.MatchString(p.Amount) || !decimal.MatchString(p.ReservationID) || !decimal.MatchString(p.SettlementID) {
				return s, invalid
			}
		}
		if !regexp.MustCompile("^[a-z0-9-]{1,32}$").MatchString(r.Operation) || !regexp.MustCompile("^[A-Za-z0-9 -]{1,48}$").MatchString(r.Payee) || !decimal.MatchString(r.Amount) || !decimal.MatchString(r.Reservation) || !decimal.MatchString(r.Settlement) || !decimal.MatchString(r.Timestamp) {
			return s, invalid
		}
	}
	return s, nil
}
func run() error {
	fmt.Fprintln(os.Stderr, "Enter one-use viewer code")
	fd := int(os.Stdin.Fd())
	interactive := term.IsTerminal(fd)
	scanner := bufio.NewScanner(os.Stdin)
	var code string
	if interactive {
		raw, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return err
		}
		code = string(raw)
	} else if scanner.Scan() {
		code = scanner.Text()
	} else {
		return invalid
	}
	s, err := read(code)
	if err != nil {
		return err
	}
	if len(os.Args) == 3 && os.Args[1] == "--workstation" {
		if len(s.History) > 64 {
			return errors.New("snapshot exceeds 64 transfers, use the terminal for complete history")
		}
		cmd := exec.Command(os.Args[2])
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Env = append(os.Environ(), "LATINUM_ORGANISATION="+s.Organisation, "LATINUM_SCOPE="+s.Scope, "LATINUM_AVAILABLE="+s.Available, "LATINUM_RECEIVED="+s.Received, "LATINUM_EVIDENCE="+s.Evidence, "LATINUM_ASOF="+time.UnixMilli(s.AsOf).UTC().Format(time.RFC3339))
		var lines []string
		for _, r := range s.History {
			if len(r.Postings) != 1 || r.Postings[0].Debit != "escrow" || r.Postings[0].Credit != "beneficiary" || (s.Currency != "GBP" && s.Currency != "USD" && s.Currency != "EUR") {
				return errors.New("use the terminal to inspect this ledger and its complete posting history")
			}
			lines = append(lines, strings.Join([]string{r.Operation, r.Payee, r.Amount, r.Reservation, r.Settlement}, "|"))
		}
		cmd.Env = append(cmd.Env, "LATINUM_HISTORY="+strings.Join(lines, "\n"))
		return cmd.Run()
	}
	if len(os.Args) != 1 {
		return errors.New("usage: terminal [--workstation EXECUTABLE]")
	}
	if s.Domain != "" {
		fmt.Println("Installed domain · Read-only snapshot")
		fmt.Println(s.Domain)
	}
	money := func(value string) string {
		scale := int(s.Scale)
		if len(value) <= scale {
			value = strings.Repeat("0", scale+1-len(value)) + value
		}
		cut := len(value) - scale
		return s.Currency + " " + value[:cut] + "." + value[cut:]
	}
	filter := ""
	for {
		fmt.Printf("%s  revision %d  %s\nEscrow %s  Beneficiary %s\n", s.Organisation, s.Revision, time.UnixMilli(s.AsOf).UTC(), money(s.Available), money(s.Received))
		count := 0
		for _, r := range s.History {
			if !strings.Contains(strings.ToLower(r.Operation+" "+r.Payee), filter) {
				continue
			}
			count++
			fmt.Printf("%s  %s  %s\n", r.Operation, r.Payee, money(r.Amount))
			for _, p := range r.Postings {
				fmt.Printf("  %s -> %s  %s  reserved %s  settled %s\n", p.Debit, p.Credit, money(p.Amount), p.ReservationID, p.SettlementID)
			}
		}
		fmt.Printf("%d of %d settlements. Reconciled snapshot %s\n", count, len(s.History), s.Evidence)
		if !interactive {
			return nil
		}
		fmt.Fprint(os.Stderr, "Filter by reference or payee, Enter for all, /quit to exit > ")
		if !scanner.Scan() {
			return scanner.Err()
		}
		filter = strings.ToLower(strings.TrimSpace(scanner.Text()))
		if filter == "/quit" {
			return nil
		}
	}
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
