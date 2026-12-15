package monitoring

import (
	"context"
	"encoding/json"
	"fmt"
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
	sel := fmt.Sprintf(`namespace=%q,pod=~%q`, t.Namespace, podRegex(t.Name))
	pvc := fmt.Sprintf(`namespace=%q,persistentvolumeclaim=~%q`, t.Namespace, podRegex(t.Name))
	return map[string]string{
		CPU:            fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{%s,container="postgres"}[2m]))`, sel),
		Memory:         fmt.Sprintf(`sum(container_memory_working_set_bytes{%s,container="postgres"})`, sel),
		Storage:        fmt.Sprintf(`sum(kubelet_volume_stats_used_bytes{%s})`, pvc),
		Connections:    fmt.Sprintf(`sum(cnpg_backends_total{%s})`, sel),
		TPS:            fmt.Sprintf(`sum(rate(cnpg_pg_stat_database_xact_commit{%[1]s,datname!~"template.*"}[2m]) + rate(cnpg_pg_stat_database_xact_rollback{%[1]s,datname!~"template.*"}[2m]))`, sel),
		CacheHitRatio:  fmt.Sprintf(`sum(rate(cnpg_pg_stat_database_blks_hit{%[1]s}[5m])) / clamp_min(sum(rate(cnpg_pg_stat_database_blks_hit{%[1]s}[5m])) + sum(rate(cnpg_pg_stat_database_blks_read{%[1]s}[5m])), 1)`, sel),
		ReplicationLag: fmt.Sprintf(`max(cnpg_pg_replication_lag{%s})`, sel),
		WALRate:        fmt.Sprintf(`sum(rate(cnpg_collector_wal_bytes{%s}[5m]))`, sel),
	}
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
	out := map[string]float64{}
	for key, q := range Queries(t) {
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
	if err != nil {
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
	q := fmt.Sprintf(`max by (namespace, pod) (cnpg_pg_replication_lag{namespace=~%q})`, strings.Join(nss, "|"))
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
		// Instance pods are "<cluster>-<n>".
		pod := r.Metric["pod"]
		i := strings.LastIndex(pod, "-")
		if i <= 0 {
			continue
		}
		key := r.Metric["namespace"] + "/" + pod[:i]
		if pt.V > out[key] {
			out[key] = pt.V
		}
	}
	return out, nil
}

func regexpQuote(s string) string { return strings.NewReplacer(".", `\.`).Replace(s) }
