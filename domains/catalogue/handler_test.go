package catalogue

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestClientAccess(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	a := Archive{dir}
	g := Access{Scope{"tenant", 80001}, true, true, true, true}
	raw, err := os.ReadFile("../marketplace/example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	h, s, err := a.Install(Head{}, g, Binding{g.Scope, "marketplace", "1.0.0", Digest(raw)}, raw)
	if err != nil {
		t.Fatal(err)
	}
	handler := a.Handler(func(*http.Request) (Session, error) {
		return Session{Head: h, Grant: g, Selection: s, Objects: []Object{{g.Scope, "local-node", "order", nil}}}, nil
	})
	check := func(format, method, path string, status int, want string) {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Accept", format)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(w.Body.String(), want) || status != 200 && strings.Contains(w.Body.String(), "local-node") {
			t.Fatal(format, w.Code, w.Body.String())
		}
	}
	for _, fmt := range []string{"text/html", "text/plain", "application/json"} {
		check(fmt, "GET", "/domain", 200, "local-node")
		check(fmt, "POST", "/domain", 405, "")
		check(fmt, "GET", "/domain?tenant=foreign", 404, "")
		g.Read = false
		check(fmt, "GET", "/domain", 403, "")
		g.Read = true
		g.PackageAllows = false
		check(fmt, "GET", "/domain", 403, "")
		g.PackageAllows = true
	}
	h, err = a.Remove(h, g, s)
	if err != nil {
		t.Fatal(err)
	}
	check("text/html", "GET", "/domain", 403, "")
}
