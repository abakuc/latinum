package catalogue

import (
	"bytes"
	"encoding/json"
	"net/http"
)

// Session is assembled server-side on each request. Grant and Head must
// come from the authenticated host, never from client-selected identifiers.
type Session struct {
	Head      Head
	Grant     Access
	Selection Selection
	Objects   []Object
	Edges     []Edge
}
type Resolve func(*http.Request) (Session, error)

// Handler exposes one read-only, versionless projection. The host supplies
// its session resolver and transport. No permission survives a new request.
func (a Archive) Handler(resolve Resolve) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Vary", "Accept")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		if r.URL.Path != "/domain" || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			w.WriteHeader(405)
			return
		}
		if resolve == nil {
			w.WriteHeader(403)
			return
		}
		session, err := resolve(r)
		if err != nil {
			w.WriteHeader(403)
			return
		}
		v, err := a.View(session.Head, session.Grant, session.Selection, session.Objects, session.Edges)
		if err != nil {
			w.WriteHeader(403)
			return
		}
		var data bytes.Buffer
		switch r.Header.Get("Accept") {
		case "application/json":
			w.Header().Set("Content-Type", "application/json")
			err = json.NewEncoder(&data).Encode(v)
		case "text/plain":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			err = v.Text(&data)
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			err = v.HTML(&data)
		}
		if err != nil {
			w.WriteHeader(500)
			return
		}
		_, _ = w.Write(data.Bytes())
	})
}
