package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/shjeon0708/kubedb-manager/backend/internal/alerts"
	"github.com/shjeon0708/kubedb-manager/backend/internal/audit"
	"github.com/shjeon0708/kubedb-manager/backend/internal/auth"
	"github.com/shjeon0708/kubedb-manager/backend/internal/cluster"
	"github.com/shjeon0708/kubedb-manager/backend/internal/config"
	"github.com/shjeon0708/kubedb-manager/backend/internal/database"
	"github.com/shjeon0708/kubedb-manager/backend/internal/demo"
	"github.com/shjeon0708/kubedb-manager/backend/internal/events"
	"github.com/shjeon0708/kubedb-manager/backend/internal/monitoring"
)

// newDemoServer runs the real handlers against the demo fake cluster.
func newDemoServer(t *testing.T) *httptest.Server {
	t.Helper()
	return newServerFor(t, "production", "staging", "development")
}

func newServerFor(t *testing.T, namespaces ...string) *httptest.Server {
	t.Helper()
	hash, _ := bcrypt.GenerateFromPassword([]byte("pw"), bcrypt.MinCost)
	cfg := &config.Config{Namespaces: namespaces, Demo: true}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	clients := demo.NewClients(time.Now())
	pw := func() (string, error) { return "x", nil }
	srv := New(Deps{
		Config: cfg, Version: "test",
		Auth:      auth.New("admin", string(hash), []byte("0123456789abcdef0123456789abcdef"), time.Hour),
		Databases: database.NewService(clients, cfg.Namespaces, cfg.NamespaceAllowed, pw, log),
		Clusters:  cluster.NewService(clients, cfg.Namespaces, demo.OperatorNamespace),
		Events:    events.NewService(clients, cfg.Namespaces, cfg.NamespaceAllowed),
		Metrics:   monitoring.Demo{Now: time.Now},
		Audit:     audit.SlogLogger{L: log},
		Log:       log,
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func login(t *testing.T, ts *httptest.Server) *http.Cookie {
	t.Helper()
	resp, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json", strings.NewReader(`{"username":"admin","password":"pw"}`))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("login: %v %v", err, resp.Status)
	}
	for _, c := range resp.Cookies() {
		if c.Name == auth.CookieName {
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				t.Fatalf("session cookie must be HttpOnly and SameSite=Strict: %+v", c)
			}
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func do(t *testing.T, ts *httptest.Server, c *http.Cookie, method, path, body string) (*http.Response, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, ts.URL+path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if c != nil {
		req.AddCookie(c)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	b, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(b, &out)
	return resp, out
}

func TestProtectedRoutesNeedLogin(t *testing.T) {
	ts := newDemoServer(t)
	for _, p := range []string{"/api/v1/databases", "/api/v1/overview", "/api/v1/clusters", "/api/v1/events"} {
		if resp, _ := do(t, ts, nil, "GET", p, ""); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
	if resp, _ := do(t, ts, nil, "GET", "/healthz", ""); resp.StatusCode != 200 {
		t.Errorf("healthz: %d", resp.StatusCode)
	}
}

func TestLoginRateLimit(t *testing.T) {
	ts := newDemoServer(t)
	var last int
	for i := 0; i < 6; i++ {
		resp, _ := do(t, ts, nil, "POST", "/api/v1/auth/login", `{"username":"admin","password":"nope"}`)
		last = resp.StatusCode
	}
	if last != http.StatusForbidden {
		t.Fatalf("6th failed login should be throttled, got %d", last)
	}
}

func TestDatabaseLifecycle(t *testing.T) {
	ts := newDemoServer(t)
	c := login(t, ts)

	resp, body := do(t, ts, c, "POST", "/api/v1/databases", `{"name":"BAD","namespace":"staging"}`)
	if resp.StatusCode != http.StatusUnprocessableEntity || body["error"].(map[string]any)["fields"] == nil {
		t.Fatalf("invalid create: %d %v", resp.StatusCode, body)
	}
	resp, _ = do(t, ts, c, "POST", "/api/v1/databases", `{"name":"payments","namespace":"staging","instances":2}`)
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Location") != "/api/v1/databases/staging/payments" {
		t.Fatalf("create: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, body = do(t, ts, c, "GET", "/api/v1/databases/staging/payments", "")
	if resp.StatusCode != 200 || body["name"] != "payments" {
		t.Fatalf("get: %d %v", resp.StatusCode, body)
	}
	// Lists must be [] rather than null: the UI reads .length on them.
	for _, k := range []string{"diagnoses", "instanceList", "conditions"} {
		if _, ok := body[k].([]any); !ok {
			t.Errorf("%s is %T, want a JSON array", k, body[k])
		}
	}
	resp, body = do(t, ts, c, "GET", "/api/v1/databases/staging/payments/manifest", "")
	if resp.StatusCode != 200 || !strings.Contains(body["yaml"].(string), "kind: Cluster") {
		t.Fatalf("manifest: %d", resp.StatusCode)
	}
	resp, _ = do(t, ts, c, "DELETE", "/api/v1/databases/staging/payments", `{"confirm":"payments"}`)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	resp, _ = do(t, ts, c, "GET", "/api/v1/databases/staging/payments", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("after delete: %d", resp.StatusCode)
	}
}

func TestMutationsRequireJSON(t *testing.T) {
	ts := newDemoServer(t)
	c := login(t, ts)
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/databases", strings.NewReader("name=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(c)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("form post accepted: %d", resp.StatusCode)
	}
}

func TestOverviewFlagsDemoIncidents(t *testing.T) {
	ts := newDemoServer(t)
	c := login(t, ts)
	resp, body := do(t, ts, c, "GET", "/api/v1/overview", "")
	if resp.StatusCode != 200 {
		t.Fatalf("overview: %d", resp.StatusCode)
	}
	ids := map[string]bool{}
	for _, a := range body["needsAttention"].([]any) {
		ids[a.(map[string]any)["database"].(map[string]any)["id"].(string)] = true
	}
	if !ids["production/production"] || !ids["production/billing"] {
		t.Fatalf("expected lagging and OOM databases to need attention, got %v", ids)
	}
}

// A fresh install has no databases. The UI reads .length on these, so they must be [] rather than null.
func TestOverviewWithoutDatabasesReturnsArrays(t *testing.T) {
	ts := newServerFor(t, "empty")
	c := login(t, ts)
	resp, body := do(t, ts, c, "GET", "/api/v1/overview", "")
	if resp.StatusCode != 200 {
		t.Fatalf("overview: %d", resp.StatusCode)
	}
	for _, k := range []string{"needsAttention", "recentDatabases", "recentEvents", "usage"} {
		if _, ok := body[k].([]any); !ok {
			t.Errorf("%s is %T, want a JSON array", k, body[k])
		}
	}
}

func TestAlertsAPI(t *testing.T) {
	ts := newDemoServer(t)
	if resp, _ := do(t, ts, nil, "GET", "/api/v1/alerts", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("alerts without login: %d", resp.StatusCode)
	}
	c := login(t, ts)
	resp, body := do(t, ts, c, "GET", "/api/v1/alerts", "")
	if resp.StatusCode != 200 || len(body["rules"].([]any)) == 0 {
		t.Fatalf("alerts: %d %v", resp.StatusCode, body)
	}
	for _, k := range []string{"active", "rules", "channels", "history", "metrics", "channelTypes"} {
		if _, ok := body[k].([]any); !ok {
			t.Errorf("%s is %T, want a JSON array", k, body[k])
		}
	}
	resp, body = do(t, ts, c, "POST", "/api/v1/alerts/rules", `{"name":"CPU","metric":"cpuPercent","operator":">","threshold":70,"severity":"warning","enabled":true}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create rule: %d %v", resp.StatusCode, body)
	}
	path := "/api/v1/alerts/rules/" + body["id"].(string)
	if resp, _ = do(t, ts, c, "PUT", path, `{"name":"CPU","metric":"cpuPercent","operator":">","threshold":-1,"severity":"warning"}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid rule: %d", resp.StatusCode)
	}
	if resp, _ = do(t, ts, c, "DELETE", path, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete rule: %d", resp.StatusCode)
	}
}

// Every condition offered in the UI must receive a value from a full metrics provider.
func TestAlertSamplesCoverTheCatalog(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	clients := demo.NewClients(time.Now())
	ns := []string{"production"}
	cfg := &config.Config{Namespaces: ns, Demo: true}
	srv := New(Deps{Config: cfg, Log: log, Metrics: monitoring.Demo{Now: time.Now},
		Databases: database.NewService(clients, ns, cfg.NamespaceAllowed, nil, log)})
	samples, warning, err := srv.alertSamples(context.Background())
	if err != nil || warning != "" || len(samples) == 0 {
		t.Fatalf("samples: %v %q %d", err, warning, len(samples))
	}
	for _, s := range samples {
		if s.Database != "production/production" {
			continue
		}
		for _, m := range alerts.Metrics {
			if _, ok := s.Values[m.Key]; !ok {
				t.Errorf("no value for %s", m.Key)
			}
		}
		return
	}
	t.Fatal("demo database not found")
}
