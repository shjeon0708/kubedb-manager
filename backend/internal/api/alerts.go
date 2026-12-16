package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/shjeon0708/kubedb-manager/backend/internal/alerts"
	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
	"github.com/shjeon0708/kubedb-manager/backend/internal/monitoring"
)

func (s *Server) alertRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/alerts", s.getAlerts)
	mux.HandleFunc("POST /api/v1/alerts/rules", s.saveAlertRule)
	mux.HandleFunc("PUT /api/v1/alerts/rules/{id}", s.saveAlertRule)
	mux.HandleFunc("DELETE /api/v1/alerts/rules/{id}", s.deleteAlertRule)
	mux.HandleFunc("POST /api/v1/alerts/channels", s.saveAlertChannel)
	mux.HandleFunc("PUT /api/v1/alerts/channels/{id}", s.saveAlertChannel)
	mux.HandleFunc("DELETE /api/v1/alerts/channels/{id}", s.deleteAlertChannel)
	mux.HandleFunc("POST /api/v1/alerts/channels/{id}/test", s.testAlertChannel)
}

// RunAlerts checks the alert rules until ctx ends.
func (s *Server) RunAlerts(ctx context.Context) { s.alerts.Run(ctx) }

// alertSamples reads the value of every alert condition for every database.
func (s *Server) alertSamples(ctx context.Context) ([]alerts.Sample, string, error) {
	dbs, err := s.databases.List(ctx, "")
	if err != nil {
		return nil, "", err
	}
	s.withLag(ctx, dbs)
	out := make([]alerts.Sample, 0, len(dbs))
	warning := ""
	for _, d := range dbs {
		v := map[string]float64{
			alerts.Status:        float64(d.Status.Level()),
			alerts.InstancesDown: float64(max(d.Instances-d.ReadyInstances, 0)),
		}
		out = append(out, alerts.Sample{Database: d.ID, Values: v})
		if warning != "" {
			continue // Prometheus already failed; do not wait for it once per database
		}
		t := targetOf(d)
		m, err := s.metrics.Health(ctx, t)
		if err != nil {
			var ae *apperr.Error
			if errors.As(err, &ae) && ae.Kind == apperr.Unavailable {
				warning = "Prometheus is not configured, so only status and instance conditions are checked."
			} else {
				warning = "Prometheus did not answer, so only status and instance conditions are checked."
				s.log.Warn("alert metrics unavailable", "err", err)
			}
			continue
		}
		set := func(key, from string, scale float64) {
			if x, ok := m[from]; ok {
				v[key] = x * scale
			}
		}
		percent := func(key, from string, limit float64) {
			if limit > 0 {
				set(key, from, 100/limit)
			}
		}
		percent(alerts.CPUPercent, monitoring.CPU, t.CPULimit)
		percent(alerts.MemoryPercent, monitoring.Memory, t.MemoryLimit)
		percent(alerts.StoragePercent, monitoring.Storage, t.StorageSize)
		set(alerts.Connections, monitoring.Connections, 1)
		set(alerts.ConnectionPercent, monitoring.ConnectionRatio, 100)
		set(alerts.TPS, monitoring.TPS, 1)
		set(alerts.CacheHitPercent, monitoring.CacheHitRatio, 100)
		set(alerts.LongTransaction, monitoring.LongTransaction, 1)
		set(alerts.LockWaits, monitoring.LockWaits, 1)
		set(alerts.WALRateMB, monitoring.WALRate, 1e-6)
		set(alerts.WALPending, monitoring.WALPending, 1)
		set(alerts.UptimeMinutes, monitoring.Uptime, 1.0/60)
		set(alerts.XIDAge, monitoring.XIDAge, 1e-6)
		if d.Instances > 1 {
			set(alerts.ReplicationLag, monitoring.ReplicationLag, 1)
		}
	}
	return out, warning, nil
}

func (s *Server) getAlerts(w http.ResponseWriter, r *http.Request) {
	v, err := s.alerts.View(r.Context())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// saved answers a create (201) or an update (200).
func (s *Server) saved(w http.ResponseWriter, r *http.Request, action, name string, v any, err error) {
	s.record(r, action, name, err)
	switch {
	case err != nil:
		s.writeError(w, r, err)
	case r.Method == http.MethodPost:
		writeJSON(w, http.StatusCreated, v)
	default:
		writeJSON(w, http.StatusOK, v)
	}
}

func (s *Server) done(w http.ResponseWriter, r *http.Request, action string, err error) {
	s.record(r, action, r.PathValue("id"), err)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) saveAlertRule(w http.ResponseWriter, r *http.Request) {
	var req alerts.Rule
	if err := decode(r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	out, err := s.alerts.SaveRule(r.Context(), r.PathValue("id"), req)
	s.saved(w, r, "alert.rule.save", req.Name, out, err)
}

func (s *Server) deleteAlertRule(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, "alert.rule.delete", s.alerts.DeleteRule(r.Context(), r.PathValue("id")))
}

func (s *Server) saveAlertChannel(w http.ResponseWriter, r *http.Request) {
	var req alerts.Channel
	if err := decode(r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	out, err := s.alerts.SaveChannel(r.Context(), r.PathValue("id"), req)
	s.saved(w, r, "alert.channel.save", req.Name, out, err)
}

func (s *Server) deleteAlertChannel(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, "alert.channel.delete", s.alerts.DeleteChannel(r.Context(), r.PathValue("id")))
}

func (s *Server) testAlertChannel(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if err := decode(r, &req); err != nil { // keeps the JSON-only CSRF rule
		s.writeError(w, r, err)
		return
	}
	s.done(w, r, "alert.channel.test", s.alerts.TestChannel(r.Context(), r.PathValue("id")))
}
