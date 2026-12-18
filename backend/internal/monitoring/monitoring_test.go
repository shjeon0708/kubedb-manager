package monitoring

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseRange(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r, err := ParseRange("", "", "", now)
	if err != nil || r.End.Sub(r.Start) != time.Hour || r.Step != 30*time.Second {
		t.Fatalf("default range: %+v %v", r, err)
	}
	if r, _ := ParseRange("15m", "", "", now); r.Step != 15*time.Second {
		t.Fatalf("15m step floor: %v", r.Step)
	}
	if _, err := ParseRange("2y", "", "", now); err == nil {
		t.Fatal("unknown preset accepted")
	}
	if _, err := ParseRange("", "2026-01-02T00:00:00Z", "2026-01-01T00:00:00Z", now); err == nil {
		t.Fatal("start after end accepted")
	}
	if r, err := ParseRange("", "2026-01-01T00:00:00Z", "2026-01-01T06:00:00Z", now); err != nil || r.Step != 3*time.Minute {
		t.Fatalf("custom range: %+v %v", r, err)
	}
}

func TestQueriesAreScopedToTheDatabase(t *testing.T) {
	for key, q := range Queries(Target{Namespace: "prod", Name: "orders"}) {
		if !strings.Contains(q, `namespace="prod"`) || !strings.Contains(q, `orders-[0-9]+`) {
			t.Errorf("%s query not scoped: %s", key, q)
		}
	}
}

func TestMySQLQueriesAreScopedToTheDatabase(t *testing.T) {
	target := Target{Namespace: "prod", Name: "shop", MySQL: true}
	for _, set := range []map[string]string{Queries(target), healthQueries(target)} {
		for key, q := range set {
			if !strings.Contains(q, `namespace="prod"`) || !strings.Contains(q, `shop-mysql-[0-9]+`) || strings.Contains(q, "cnpg_") {
				t.Errorf("%s query: %s", key, q)
			}
		}
	}
	for _, key := range AllMetrics {
		if Queries(target)[key] == "" {
			t.Errorf("no MySQL query for %s", key)
		}
	}
}

func TestPrometheusReplicationLagFoldsPods(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if !strings.Contains(r.Form.Get("query"), "cnpg_pg_replication_lag") {
			t.Errorf("unexpected query %s", r.Form.Get("query"))
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[
			{"metric":{"namespace":"prod","pod":"orders-2"},"value":[1700000000,"1.5"]},
			{"metric":{"namespace":"prod","pod":"orders-3"},"value":[1700000000,"12.25"]},
			{"metric":{"namespace":"prod","pod":"billing-2"},"value":[1700000000,"0"]},
			{"metric":{"namespace":"prod","pod":"shop-mysql-1"},"value":[1700000000,"4"]}]}}`))
	}))
	defer srv.Close()
	got, err := NewPrometheus(srv.URL).ReplicationLag(context.Background(), []Target{{Namespace: "prod", Name: "orders"}, {Namespace: "prod", Name: "shop", MySQL: true}})
	if err != nil {
		t.Fatal(err)
	}
	if got["prod/orders"] != 12.25 || got["prod/billing"] != 0 || got["prod/shop"] != 4 {
		t.Fatalf("lag = %v", got)
	}
}

func TestPrometheusErrorIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"status":"error","error":"parse error"}`))
	}))
	defer srv.Close()
	if _, err := NewPrometheus(srv.URL).Current(context.Background(), Target{Namespace: "a", Name: "b"}); err == nil || !strings.Contains(err.Error(), "parse error") {
		t.Fatalf("want prometheus error, got %v", err)
	}
}
