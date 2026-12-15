package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDashboardFiles(t *testing.T) {
	e := newEnv(t)
	for path, want := range map[string]struct{ contentType, cache, body string }{
		"/":              {"text/html", "no-cache", "<title>hub</title>"},
		"/assets/app.js": {"text/javascript", "public, max-age=31536000, immutable", "export {}"},
	} {
		w := e.do("GET", path, "", header("Sec-Fetch-Site", "cross-site")) // following a link is fine
		e.want(w, 200, "")
		h := w.Header()
		if !strings.HasPrefix(h.Get("Content-Type"), want.contentType) || h.Get("Cache-Control") != want.cache {
			t.Errorf("%s: %v", path, h)
		}
		if !strings.Contains(w.Body.String(), want.body) {
			t.Errorf("%s: body %q", path, w.Body)
		}
		if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || strings.Contains(csp, "unsafe") {
			t.Errorf("%s: CSP %q", path, csp)
		}
	}
	for _, path := range []string{"/assets/nope.js", "/assets/..%2findex.html", "/assets/", "/index.html", "/api/v1/nope", "/.gitkeep"} {
		w := e.do("GET", path, "")
		e.want(w, 404, "not_found")
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: a 404 is cacheable", path)
		}
	}
	e.want(e.do("GET", "/", "", header("Host", "evil.example")), 421, "bad_host")

	e.srv.cfg.Dashboard = nil // built without the web app
	e.want(e.do("GET", "/", ""), 404, "not_found")
}

func TestPairingCodeListsRemoteHosts(t *testing.T) {
	e := newEnv(t)
	w := e.do("POST", "/api/v1/admin/pairing-codes", `{"name":"phone","scopes":"read"}`, bearer(e.token("admin")))
	e.want(w, 201, "")
	var got struct{ Hosts []string }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Hosts) != 1 || got.Hosts[0] != "hub.local" {
		t.Fatalf("hosts = %v, %v", got.Hosts, err)
	}
}

func TestHistoryFilterValidation(t *testing.T) {
	e := newEnv(t)
	read := bearer(e.token("read"))
	e.want(e.do("GET", "/api/v1/history?q=x&skipped=true", "", read), 200, "")
	e.want(e.do("GET", "/api/v1/history?skipped=1", "", read), 400, "bad_request")
	e.want(e.do("GET", "/api/v1/history?q="+strings.Repeat("x", 201), "", read), 400, "bad_request")
	e.want(e.do("GET", "/api/v1/stats/daily?days=367", "", read), 400, "bad_request")
	e.want(e.do("GET", "/api/v1/stats/top?by=album", "", read), 200, "")
}
