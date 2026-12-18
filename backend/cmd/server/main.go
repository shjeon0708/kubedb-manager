// Command server runs the KubeDB Manager API.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/shjeon0708/kubedb-manager/backend/internal/alerts"
	"github.com/shjeon0708/kubedb-manager/backend/internal/api"
	"github.com/shjeon0708/kubedb-manager/backend/internal/audit"
	"github.com/shjeon0708/kubedb-manager/backend/internal/auth"
	"github.com/shjeon0708/kubedb-manager/backend/internal/cluster"
	"github.com/shjeon0708/kubedb-manager/backend/internal/config"
	"github.com/shjeon0708/kubedb-manager/backend/internal/database"
	"github.com/shjeon0708/kubedb-manager/backend/internal/demo"
	"github.com/shjeon0708/kubedb-manager/backend/internal/events"
	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
	"github.com/shjeon0708/kubedb-manager/backend/internal/monitoring"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var (
		clients   *kube.Clients
		metrics   api.Metrics
		operators = cluster.OperatorNamespaces{
			PostgreSQL: envOr("KDM_OPERATOR_NAMESPACE", "cnpg-system"),
			MySQL:      os.Getenv("KDM_MYSQL_OPERATOR_NAMESPACE"),
		}
	)
	if cfg.Demo {
		log.Warn("DEMO MODE: using in-memory fake Kubernetes clients. Login admin / demo (unless overridden).")
		clients = demo.NewClients(time.Now())
		go demo.Simulate(ctx, clients, cfg.Namespaces, log)
		metrics = monitoring.Demo{Now: time.Now}
		operators = demo.Operators
	} else {
		if clients, err = kube.NewFromEnvironment(); err != nil {
			return err
		}
		if cfg.PrometheusURL != "" {
			metrics = monitoring.NewPrometheus(cfg.PrometheusURL)
		} else {
			metrics = monitoring.Disabled{}
		}
	}

	var alertStore alerts.Store
	if !cfg.Demo && cfg.AlertsSecret != "" && cfg.PodNamespace != "" {
		alertStore = &alerts.SecretStore{Client: clients.Core, Namespace: cfg.PodNamespace, Name: cfg.AlertsSecret}
	} else {
		log.Warn("alert rules and channels are kept in memory and lost on restart")
	}

	srv := api.New(api.Deps{
		Config:     cfg,
		Version:    version,
		Auth:       auth.New(cfg.AdminUsername, cfg.AdminPasswordHash, cfg.JWTSecret, cfg.SessionTTL),
		Databases:  database.NewService(clients, cfg.Namespaces, cfg.NamespaceAllowed, randomPassword, log),
		Clusters:   cluster.NewService(clients, cfg.Namespaces, operators),
		Events:     events.NewService(clients, cfg.Namespaces, cfg.NamespaceAllowed),
		Metrics:    metrics,
		Audit:      audit.SlogLogger{L: log},
		Log:        log,
		AlertStore: alertStore,
	})

	go srv.RunAlerts(ctx)

	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.ListenAddr, "version", version, "namespaces", cfg.Namespaces, "monitoring", metrics.Name())
		errc <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	}
	return nil
}

// randomPassword returns 32 random bytes, URL-safe base64 encoded.
func randomPassword() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
