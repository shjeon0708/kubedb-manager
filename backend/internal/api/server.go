// Package api exposes the REST API under /api/v1.
package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/shjeon0708/kubedb-manager/backend/internal/alerts"
	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
	"github.com/shjeon0708/kubedb-manager/backend/internal/audit"
	"github.com/shjeon0708/kubedb-manager/backend/internal/auth"
	"github.com/shjeon0708/kubedb-manager/backend/internal/cluster"
	"github.com/shjeon0708/kubedb-manager/backend/internal/config"
	"github.com/shjeon0708/kubedb-manager/backend/internal/database"
	"github.com/shjeon0708/kubedb-manager/backend/internal/events"
	"github.com/shjeon0708/kubedb-manager/backend/internal/monitoring"
	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

// Metrics is what the API needs from a monitoring provider.
type Metrics interface {
	monitoring.Provider
	monitoring.LagReader
}

// Server wires the services to HTTP routes.
type Server struct {
	cfg       *config.Config
	version   string
	auth      *auth.Authenticator
	databases *database.Service
	clusters  *cluster.Service
	events    *events.Service
	metrics   Metrics
	alerts    *alerts.Service
	audit     audit.Logger
	log       *slog.Logger
	limiter   *loginLimiter
	now       func() time.Time
}

// Deps are the server's collaborators.
type Deps struct {
	Config    *config.Config
	Version   string
	Auth      *auth.Authenticator
	Databases *database.Service
	Clusters  *cluster.Service
	Events    *events.Service
	Metrics   Metrics
	Audit     audit.Logger
	Log       *slog.Logger
	// AlertStore keeps alert rules and channels; nil keeps them in memory.
	AlertStore alerts.Store
}

// New builds the server.
func New(d Deps) *Server {
	s := &Server{
		cfg: d.Config, version: d.Version, auth: d.Auth, databases: d.Databases, clusters: d.Clusters,
		events: d.Events, metrics: d.Metrics, audit: d.Audit, log: d.Log,
		limiter: newLoginLimiter(5, time.Minute), now: time.Now,
	}
	if d.AlertStore == nil {
		d.AlertStore = &alerts.MemoryStore{}
	}
	s.alerts = alerts.NewService(d.AlertStore, s.alertSamples, d.Log)
	return s
}

// Handler returns the complete HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ready"}) })

	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	mux.HandleFunc("GET /api/v1/system/info", s.systemInfo)

	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/v1/auth/me", s.me)
	protected.HandleFunc("GET /api/v1/overview", s.overview)
	protected.HandleFunc("GET /api/v1/clusters", s.listClusters)
	protected.HandleFunc("GET /api/v1/clusters/{id}", s.getCluster)
	protected.HandleFunc("GET /api/v1/storageclasses", s.storageClasses)
	protected.HandleFunc("GET /api/v1/namespaces", s.namespaces)
	protected.HandleFunc("GET /api/v1/databases", s.listDatabases)
	protected.HandleFunc("POST /api/v1/databases", s.createDatabase)
	protected.HandleFunc("POST /api/v1/databases/preview", s.previewDatabase)
	protected.HandleFunc("GET /api/v1/databases/{namespace}/{name}", s.getDatabase)
	protected.HandleFunc("PATCH /api/v1/databases/{namespace}/{name}", s.updateDatabase)
	protected.HandleFunc("DELETE /api/v1/databases/{namespace}/{name}", s.deleteDatabase)
	protected.HandleFunc("GET /api/v1/databases/{namespace}/{name}/manifest", s.manifest)
	protected.HandleFunc("GET /api/v1/databases/{namespace}/{name}/metrics", s.databaseMetrics)
	protected.HandleFunc("GET /api/v1/databases/{namespace}/{name}/events", s.databaseEvents)
	protected.HandleFunc("GET /api/v1/events", s.listEvents)
	s.alertRoutes(protected)
	mux.Handle("/api/v1/", s.auth.Require(protected))

	return recoverPanics(s.log, logRequests(s.log, securityHeaders(mux)))
}

// ---- auth ----

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	addr := clientAddr(r)
	if s.limiter.Blocked(addr) {
		s.writeError(w, r, &apperr.Error{Kind: apperr.Forbidden, Message: "Too many failed logins. Try again in a minute."})
		return
	}
	var req loginRequest
	if err := decode(r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	token, user, err := s.auth.Login(req.Username, req.Password)
	if err != nil {
		s.limiter.Fail(addr)
		s.audit.Log(r.Context(), audit.Record{User: req.Username, Action: "auth.login", Result: "denied", Remote: addr})
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"code": "unauthorized", "message": "Invalid username or password"}})
		return
	}
	s.limiter.Reset(addr)
	s.audit.Log(r.Context(), audit.Record{User: user.Name, Action: "auth.login", Result: "success", Remote: addr})
	http.SetCookie(w, &http.Cookie{
		Name: auth.CookieName, Value: token, Path: "/", HttpOnly: true, Secure: s.cfg.SecureCookie,
		SameSite: http.SameSiteStrictMode, MaxAge: int(s.auth.TTL().Seconds()),
	})
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "token": token, "expiresIn": int(s.auth.TTL().Seconds())})
}

func (s *Server) logout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: "", Path: "/", HttpOnly: true, Secure: s.cfg.SecureCookie, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) systemInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version":           s.version,
		"demo":              s.cfg.Demo,
		"monitoring":        s.metrics.Name(),
		"engines":           []string{database.EnginePostgreSQL},
		"postgresVersions":  database.SupportedVersions,
		"backupSchedules":   database.SchedulePresets,
		"replicationLagSec": map[string]float64{"warning": database.LagWarning, "degraded": database.LagDegraded},
	})
}

func (s *Server) record(r *http.Request, action, target string, err error) {
	u, _ := auth.UserFrom(r.Context())
	result := "success"
	if err != nil {
		result = kindToHTTP[apperr.As(err).Kind].code
	}
	s.audit.Log(r.Context(), audit.Record{User: u.Name, Action: action, Target: target, Result: result, Remote: clientAddr(r)})
}

// ---- clusters ----

func (s *Server) listClusters(w http.ResponseWriter, r *http.Request) {
	out, err := s.clusters.List(r.Context())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getCluster(w http.ResponseWriter, r *http.Request) {
	out, err := s.clusters.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) storageClasses(w http.ResponseWriter, r *http.Request) {
	out, err := s.clusters.StorageClasses(r.Context())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) namespaces(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg.Namespaces)
}

// ---- databases ----

// withLag applies replication-lag health to databases and returns the diagnoses per ID.
// A monitoring failure never fails the request: the databases are returned as Kubernetes reports them.
func (s *Server) withLag(ctx context.Context, dbs []database.Database) map[string]database.Diagnosis {
	targets := make([]monitoring.Target, 0, len(dbs))
	for _, d := range dbs {
		targets = append(targets, targetOf(d))
	}
	lags, err := s.metrics.ReplicationLag(ctx, targets)
	if err != nil {
		s.log.Warn("replication lag unavailable", "err", err)
		return nil
	}
	out := map[string]database.Diagnosis{}
	for i := range dbs {
		if dg := database.ApplyReplicationLag(&dbs[i], lags[dbs[i].ID]); dg != nil {
			out[dbs[i].ID] = *dg
		}
	}
	return out
}

func (s *Server) listDatabases(w http.ResponseWriter, r *http.Request) {
	dbs, err := s.databases.List(r.Context(), r.URL.Query().Get("namespace"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.withLag(r.Context(), dbs)
	writeJSON(w, http.StatusOK, dbs)
}

func (s *Server) getDatabase(w http.ResponseWriter, r *http.Request) {
	d, err := s.databases.Get(r.Context(), r.PathValue("namespace"), r.PathValue("name"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	one := []database.Database{d.Database}
	if dg, ok := s.withLag(r.Context(), one)[d.ID]; ok {
		d.Database = one[0]
		d.Diagnoses = append([]database.Diagnosis{dg}, d.Diagnoses...)
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) createDatabase(w http.ResponseWriter, r *http.Request) {
	var req database.CreateRequest
	if err := decode(r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	d, err := s.databases.Create(r.Context(), req)
	s.record(r, "database.create", req.Namespace+"/"+req.Name, err)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/databases/"+d.ID)
	writeJSON(w, http.StatusCreated, d)
}

func (s *Server) previewDatabase(w http.ResponseWriter, r *http.Request) {
	var req database.CreateRequest
	if err := decode(r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	y, err := s.databases.Preview(req)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": string(y)})
}

func (s *Server) updateDatabase(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	var req database.UpdateRequest
	if err := decode(r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	d, err := s.databases.Update(r.Context(), ns, name, req)
	s.record(r, "database.update", ns+"/"+name, err)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

type deleteRequest struct {
	Confirm string `json:"confirm"`
}

func (s *Server) deleteDatabase(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	var req deleteRequest
	if err := decode(r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	err := s.databases.Delete(r.Context(), ns, name, req.Confirm)
	s.record(r, "database.delete", ns+"/"+name, err)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) manifest(w http.ResponseWriter, r *http.Request) {
	y, err := s.databases.Manifest(r.Context(), r.PathValue("namespace"), r.PathValue("name"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": string(y)})
}

func (s *Server) databaseMetrics(w http.ResponseWriter, r *http.Request) {
	d, err := s.databases.Get(r.Context(), r.PathValue("namespace"), r.PathValue("name"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	q := r.URL.Query()
	rng, err := monitoring.ParseRange(q.Get("range"), q.Get("start"), q.Get("end"), s.now())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	out, err := s.metrics.Range(r.Context(), targetOf(d.Database), rng)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) databaseEvents(w http.ResponseWriter, r *http.Request) {
	out, err := s.events.List(r.Context(), events.Filter{Namespace: r.PathValue("namespace"), Database: r.PathValue("name"), Limit: 200})
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	out, err := s.events.List(r.Context(), events.Filter{Namespace: q.Get("namespace"), Database: q.Get("database"), Type: q.Get("type"), Limit: limit})
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- overview ----

type attention struct {
	Database  database.Database  `json:"database"`
	Diagnosis database.Diagnosis `json:"diagnosis"`
}

type usage struct {
	ID      string             `json:"id"`
	Name    string             `json:"name"`
	Status  status.Status      `json:"status"`
	Metrics map[string]float64 `json:"metrics"`
	Limits  map[string]float64 `json:"limits"`
}

type overviewResponse struct {
	Counts struct {
		Clusters  int `json:"clusters"`
		Databases int `json:"databases"`
		Healthy   int `json:"healthy"`
		Attention int `json:"attention"`
		Instances int `json:"instances"`
	} `json:"counts"`
	ByStatus        map[status.Status]int `json:"byStatus"`
	Cluster         *cluster.Summary      `json:"cluster,omitempty"`
	NeedsAttention  []attention           `json:"needsAttention"`
	RecentDatabases []database.Database   `json:"recentDatabases"`
	RecentEvents    []events.Event        `json:"recentEvents"`
	Usage           []usage               `json:"usage"`
	Monitoring      string                `json:"monitoring"`
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	dbs, err := s.databases.List(ctx, "")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	lagDiag := s.withLag(ctx, dbs)

	var out overviewResponse
	out.Monitoring = s.metrics.Name()
	out.ByStatus = map[status.Status]int{}
	out.NeedsAttention = []attention{}
	out.Usage = []usage{}
	if cl, err := s.clusters.List(ctx); err == nil {
		out.Counts.Clusters = len(cl)
		if len(cl) > 0 {
			out.Cluster = &cl[0]
		}
	}
	out.Counts.Databases = len(dbs)
	for _, d := range dbs {
		out.ByStatus[d.Status]++
		out.Counts.Instances += d.Instances
		if d.Status == status.Healthy {
			out.Counts.Healthy++
			continue
		}
		if d.Status == status.Progressing {
			continue
		}
		out.Counts.Attention++
		dg, ok := lagDiag[d.ID]
		if !ok {
			// Ask the detail view for the most relevant explanation.
			if det, err := s.databases.Get(ctx, d.Namespace, d.Name); err == nil && len(det.Diagnoses) > 0 {
				dg = det.Diagnoses[0]
			} else {
				dg = database.Diagnosis{Severity: d.Status, Code: "Status", Title: d.Phase}
			}
		}
		out.NeedsAttention = append(out.NeedsAttention, attention{Database: d, Diagnosis: dg})
	}

	recent := append([]database.Database{}, dbs...) // never nil: the UI needs [] rather than null
	sort.Slice(recent, func(i, j int) bool { return recent[i].CreatedAt.After(recent[j].CreatedAt) })
	out.RecentDatabases = recent[:min(5, len(recent))]

	if evs, err := s.events.List(ctx, events.Filter{Type: "Warning", Limit: 6}); err == nil {
		out.RecentEvents = evs
	} else {
		out.RecentEvents = []events.Event{}
	}

	for _, d := range dbs {
		cur, err := s.metrics.Current(ctx, targetOf(d))
		if err != nil {
			var ae *apperr.Error
			if errors.As(err, &ae) && ae.Kind == apperr.Unavailable {
				break // monitoring is off; the UI shows a hint instead of usage
			}
			continue
		}
		out.Usage = append(out.Usage, usage{ID: d.ID, Name: d.Name, Status: d.Status, Metrics: cur, Limits: limitsOf(d)})
	}
	writeJSON(w, http.StatusOK, out)
}

func targetOf(d database.Database) monitoring.Target {
	l := limitsOf(d)
	return monitoring.Target{
		Namespace: d.Namespace, Name: d.Name, Instances: d.Instances,
		CPULimit: l[monitoring.CPU], MemoryLimit: l[monitoring.Memory], StorageSize: l[monitoring.Storage],
	}
}

// limitsOf returns the totals that usage is measured against.
func limitsOf(d database.Database) map[string]float64 {
	n := float64(d.Instances)
	return map[string]float64{
		monitoring.CPU:     quantity(d.Resources.CPULimit) * n,
		monitoring.Memory:  quantity(d.Resources.MemoryLimit) * n,
		monitoring.Storage: quantity(d.Storage.Size) * n,
	}
}
