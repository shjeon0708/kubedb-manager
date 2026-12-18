package monitoring

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
)

// Prometheus queries a Prometheus server over its HTTP API.
type Prometheus struct {
	BaseURL string
	Client  *http.Client
}

// NewPrometheus builds a provider for the given base URL.
func NewPrometheus(base string) *Prometheus {
	return &Prometheus{BaseURL: base, Client: &http.Client{Timeout: 15 * time.Second}}
}

func (p *Prometheus) Name() string { return "prometheus" }

// Queries returns the PromQL for each metric of a database. The CloudNativePG
// exporter metrics carry the instance pod name in the "pod" label when scraped
// through a PodMonitor; container and volume metrics come from the kubelet.
func Queries(t Target) map[string]string {
	sel, pvc := t.selectors()
	if t.MySQL {
		return mysqlQueries(sel, pvc)
	}
	return map[string]string{
		CPU:    fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{%s,container="postgres"}[2m]))`, sel),
		Memory: fmt.Sprintf(`sum(container_memory_working_set_bytes{%s,container="postgres"})`, sel),
		// Host-path volumes (kind, some on-premise clusters) have no volume statistics; use the database size there.
		Storage:     fmt.Sprintf(`sum(kubelet_volume_stats_used_bytes{%s}) or sum(cnpg_pg_database_size_bytes{%s})`, pvc, sel),
		Connections: fmt.Sprintf(`sum(cnpg_backends_total{%s})`, sel),
		TPS:         fmt.Sprintf(`sum(rate(cnpg_pg_stat_database_xact_commit{%[1]s,datname!~"template.*"}[2m]) + rate(cnpg_pg_stat_database_xact_rollback{%[1]s,datname!~"template.*"}[2m]))`, sel),
		// The "> 0" leaves idle periods without a value; a ratio of almost no reads would look like a cold cache.
		CacheHitRatio:  fmt.Sprintf(`sum(rate(cnpg_pg_stat_database_blks_hit{%[1]s}[5m])) / ((sum(rate(cnpg_pg_stat_database_blks_hit{%[1]s}[5m])) + sum(rate(cnpg_pg_stat_database_blks_read{%[1]s}[5m]))) > 0)`, sel),
		ReplicationLag: fmt.Sprintf(`max(cnpg_pg_replication_lag{%s})`, sel),
		WALRate:        fmt.Sprintf(`sum(rate(cnpg_collector_wal_bytes{%s}[5m]))`, sel),
	}
}

// healthQueries returns the PromQL of the values used only by alert rules.
func healthQueries(t Target) map[string]string {
	sel, _ := t.selectors()
	if t.MySQL {
		return mysqlHealthQueries(sel)
	}
	return map[string]string{
		ConnectionRatio: fmt.Sprintf(`max(sum by (pod) (cnpg_backends_total{%[1]s,usename!="streaming_replica"}) / on (pod) max by (pod) (cnpg_pg_settings_setting{%[1]s,name="max_connections"}))`, sel),
		LongTransaction: fmt.Sprintf(`max(cnpg_backends_max_tx_duration_seconds{%s,usename!="streaming_replica"})`, sel),
		LockWaits:       fmt.Sprintf(`sum(cnpg_backends_waiting_total{%s})`, sel),
		Uptime:          fmt.Sprintf(`time() - max(cnpg_pg_postmaster_start_time{%s})`, sel),
		WALPending:      fmt.Sprintf(`max(cnpg_collector_pg_wal_archive_status{%s,value="ready"})`, sel),
		XIDAge:          fmt.Sprintf(`max(cnpg_pg_database_xid_age{%s})`, sel),
	}
}

// Health returns the current metrics together with the values used only by alert rules.
func (p *Prometheus) Health(ctx context.Context, t Target) (map[string]float64, error) {
	out, err := p.Current(ctx, t)
	if err != nil {
		return nil, err
	}
	extra, err := p.instant(ctx, healthQueries(t))
	if err != nil {
		return nil, err
	}
	maps.Copy(out, extra)
	return out, nil
}

// Range runs every metric query over the window.
func (p *Prometheus) Range(ctx context.Context, t Target, r Range) (*Series, error) {
	out := &Series{Start: r.Start, End: r.End, Step: int64(r.Step.Seconds()), Series: map[string][]Point{}, Current: map[string]float64{}, Source: p.Name()}
	for key, q := range Queries(t) {
		v := url.Values{
			"query": {q},
			"start": {strconv.FormatInt(r.Start.Unix(), 10)},
			"end":   {strconv.FormatInt(r.End.Unix(), 10)},
			"step":  {strconv.FormatInt(int64(r.Step.Seconds()), 10)},
		}
		res, err := p.query(ctx, "/api/v1/query_range", v)
		if err != nil {
			return nil, err
		}
		pts := []Point{}
		if len(res) > 0 {
			for _, pair := range res[0].Values {
				if pt, ok := toPoint(pair); ok {
					pts = append(pts, pt)
				}
			}
		}
		out.Series[key] = pts
		if len(pts) > 0 {
			out.Current[key] = pts[len(pts)-1].V
		}
	}
	return out, nil
}

// Current runs every metric query at the present instant.
func (p *Prometheus) Current(ctx context.Context, t Target) (map[string]float64, error) {
	return p.instant(ctx, Queries(t))
}

func (p *Prometheus) instant(ctx context.Context, queries map[string]string) (map[string]float64, error) {
	out := map[string]float64{}
	for key, q := range queries {
		res, err := p.query(ctx, "/api/v1/query", url.Values{"query": {q}})
		if err != nil {
			return nil, err
		}
		if len(res) > 0 {
			if pt, ok := toPoint(res[0].Value); ok {
				out[key] = pt.V
			}
		}
	}
	return out, nil
}

type promResult struct {
	Metric map[string]string `json:"metric"`
	Value  []any             `json:"value"`
	Values [][]any           `json:"values"`
}

type promResponse struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Data   struct {
		Result []promResult `json:"result"`
	} `json:"data"`
}

func (p *Prometheus) query(ctx context.Context, path string, v url.Values) ([]promResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+path, strings.NewReader(v.Encode()))
	if err != nil {
		return nil, apperr.Wrap(apperr.Internal, err, "Bad Prometheus URL")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, apperr.Wrap(apperr.Upstream, err, "Cannot reach Prometheus")
	}
	defer func() { _ = resp.Body.Close() }()
	var body promResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, apperr.Wrap(apperr.Upstream, err, "Unreadable Prometheus response (HTTP %d)", resp.StatusCode)
	}
	if body.Status != "success" {
		return nil, apperr.New(apperr.Upstream, "Prometheus query failed: %s", body.Error)
	}
	return body.Data.Result, nil
}

func toPoint(pair []any) (Point, bool) {
	if len(pair) != 2 {
		return Point{}, false
	}
	ts, ok1 := pair[0].(float64)
	s, ok2 := pair[1].(string)
	if !ok1 || !ok2 {
		return Point{}, false
	}
	v, err := strconv.ParseFloat(s, 64)
	// Prometheus answers NaN for 0/0, which JSON cannot carry.
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return Point{}, false
	}
	return Point{T: int64(ts), V: v}, true
}

// ReplicationLag reads the worst lag of every instance pod in one query and folds it per cluster.
func (p *Prometheus) ReplicationLag(ctx context.Context, targets []Target) (map[string]float64, error) {
	if len(targets) == 0 {
		return map[string]float64{}, nil
	}
	nsSet := map[string]bool{}
	var nss []string
	for _, t := range targets {
		if !nsSet[t.Namespace] {
			nsSet[t.Namespace] = true
			nss = append(nss, regexpQuote(t.Namespace))
		}
	}
	ns := fmt.Sprintf("namespace=~%q", strings.Join(nss, "|"))
	// The two sides never share a pod, so "or" simply joins them.
	q := fmt.Sprintf(`max by (namespace, pod) (cnpg_pg_replication_lag{%s}) or %s`, ns, mysqlLag(ns))
	isMySQL := map[string]bool{}
	for _, t := range targets {
		isMySQL[t.Namespace+"/"+t.Name] = t.MySQL
	}
	res, err := p.query(ctx, "/api/v1/query", url.Values{"query": {q}})
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for _, r := range res {
		pt, ok := toPoint(r.Value)
		if !ok {
			continue
		}
		// Instance pods are "<cluster>-<n>", or "<cluster>-mysql-<n>" for MySQL.
		pod := r.Metric["pod"]
		i := strings.LastIndex(pod, "-")
		if i <= 0 {
			continue
		}
		key := r.Metric["namespace"] + "/" + pod[:i]
		if name, ok := strings.CutSuffix(key, "-mysql"); ok && isMySQL[name] {
			key = name
		}
		if pt.V > out[key] {
			out[key] = pt.V
		}
	}
	return out, nil
}

func regexpQuote(s string) string { return strings.NewReplacer(".", `\.`).Replace(s) }
