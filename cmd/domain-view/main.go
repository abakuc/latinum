// Command domain-view serves one operator-selected synthetic domain over a
// private Unix socket. It has no financial writer or engine connection.
package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/abakuc/latinum/approval"
	"github.com/abakuc/latinum/domains/catalogue"
	"github.com/abakuc/latinum/internal/asset"
)

var denied = errors.New("domain unavailable")

// This independently pinned file belongs to the operator. No HTTP request or
// package definition supplies a directory, grant, archive head or data set.
type control struct {
	Workspace, Person, TokenDigest, DirectoryDigest string
	Expires                                         int64
	Session                                         catalogue.Session
}
type host struct {
	dir, pin string
	archive  catalogue.Archive
}

func read(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, denied
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, denied
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, denied
	}
	return data, nil
}
func (h host) load() (control, error) {
	var c control
	info, err := os.Lstat(h.dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return control{}, denied
	}
	data, err := read(filepath.Join(h.dir, "control.json"), 1<<20)
	if err != nil || catalogue.Digest(data) != h.pin || json.Unmarshal(data, &c) != nil {
		return control{}, denied
	}
	encoded, err := json.Marshal(c)
	var compact bytes.Buffer
	if err != nil || json.Compact(&compact, data) != nil || !bytes.Equal(compact.Bytes(), encoded) || c.Expires <= time.Now().Unix() {
		return control{}, denied
	}
	tenant, _, _ := strings.Cut(c.Workspace, "/")
	ledger := asset.For(c.Workspace)
	scope := catalogue.Scope{Tenant: tenant, Ledger: ledger.ID}
	g := &c.Session.Grant
	if ledger.ID == 0 || scope != g.Scope || scope != c.Session.Selection.Scope {
		return control{}, denied
	}
	config, err := read(filepath.Join(h.dir, "directory.yaml"), 65536)
	if err != nil || catalogue.Digest(config) != c.DirectoryDigest {
		return control{}, denied
	}
	directory, err := approval.ParseDirectory(config)
	if err != nil {
		return control{}, denied
	}
	for _, w := range directory.Workspaces {
		if w.Scope != c.Workspace {
			continue
		}
		for _, m := range w.Members {
			if m.ID == c.Person {
				g.Manage = g.Manage && m.Role == "admin"
				g.Propose = g.Propose && m.Role == "maker"
				return c, nil
			}
		}
	}
	return control{}, denied
}
func (h host) resolve(r *http.Request) (catalogue.Session, error) {
	var empty catalogue.Session
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(r.Header.Values("Authorization")) != 1 || len(token) < 32 || len(token) > 64 || strings.ContainsAny(token, " \t\r\n") {
		return empty, denied
	}
	c, err := h.load()
	if err != nil || subtle.ConstantTimeCompare([]byte(c.TokenDigest), []byte(catalogue.Digest([]byte(token)))) != 1 {
		return empty, denied
	}
	c.Session.Grant.Manage = false
	return c.Session, nil
}

// Only a successfully resolved principal can label the read-only projection.
func (h host) viewer(c control) http.Handler {
	context := catalogue.Digest([]byte(c.DirectoryDigest + "\n" + c.Workspace + "\n" + c.Person))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.archive.Handler(func(req *http.Request) (catalogue.Session, error) {
			s, err := h.resolve(req)
			if err == nil {
				w.Header().Set("X-Latinum-View", context)
			}
			return s, err
		}).ServeHTTP(w, r)
	})
}

func (h host) run(op string, input io.Reader, out io.Writer) error {
	c, err := h.load()
	if err != nil {
		return err
	}
	s := c.Session
	switch op {
	case "install":
		raw, err := io.ReadAll(io.LimitReader(input, 32769))
		if err != nil || s.Selection.Generation != 0 {
			return denied
		}
		next, selection, err := h.archive.Install(s.Head, s.Grant, s.Selection.Binding, raw)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(struct {
			Head      catalogue.Head
			Selection catalogue.Selection
		}{next, selection})
	case "remove":
		next, err := h.archive.Remove(s.Head, s.Grant, s.Selection)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(next)
	case "export":
		raw, err := h.archive.Export(s.Head, s.Grant, s.Selection.Binding)
		if err != nil {
			return err
		}
		_, err = out.Write(raw)
		return err
	case "serve":
		if !s.Grant.Read || !s.Grant.PackageAllows {
			return denied
		}
		listener, err := net.Listen("unix", filepath.Join(h.dir, "domain.sock"))
		if err != nil {
			return err
		}
		defer listener.Close()
		return (&http.Server{Handler: h.viewer(c), ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 4096}).Serve(listener)
	}
	return denied
}
func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: domain-view install|remove|export|serve PRIVATE_DIR CONTROL_SHA256")
		os.Exit(2)
	}
	h := host{os.Args[2], os.Args[3], catalogue.Archive{Directory: filepath.Join(os.Args[2], "archive")}}
	if err := h.run(os.Args[1], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "Domain operation unconfirmed. Check retained revisions before retry.")
		os.Exit(1)
	}
}
