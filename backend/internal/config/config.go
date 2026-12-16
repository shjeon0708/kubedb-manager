// Package config loads runtime settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds every runtime setting of the API server.
type Config struct {
	ListenAddr string

	AdminUsername     string
	AdminPasswordHash string
	JWTSecret         []byte
	SessionTTL        time.Duration
	// SecureCookie marks the session cookie Secure. Turn off only for plain-HTTP local development.
	SecureCookie bool

	// Namespaces the manager may create and manage databases in. Requests for any
	// other namespace are refused before they reach Kubernetes.
	Namespaces []string

	// PrometheusURL is optional. Without it the metrics endpoints answer 503.
	PrometheusURL string

	// AlertsSecret and PodNamespace locate the Secret that keeps alert rules and channels.
	// Without them the settings are lost on restart.
	AlertsSecret string
	PodNamespace string

	// Demo runs against in-memory fake Kubernetes clients seeded with sample data.
	Demo bool
}

// Load reads the configuration from the environment and validates it.
func Load() (*Config, error) {
	cfg := &Config{
		ListenAddr:        env("KDM_LISTEN_ADDR", ":8080"),
		AdminUsername:     env("KDM_ADMIN_USERNAME", "admin"),
		AdminPasswordHash: os.Getenv("KDM_ADMIN_PASSWORD_HASH"),
		JWTSecret:         []byte(os.Getenv("KDM_JWT_SECRET")),
		Namespaces:        splitList(env("KDM_NAMESPACES", "kubedb-demo")),
		PrometheusURL:     strings.TrimRight(os.Getenv("KDM_PROMETHEUS_URL"), "/"),
		AlertsSecret:      os.Getenv("KDM_ALERTS_SECRET"),
		PodNamespace:      os.Getenv("KDM_POD_NAMESPACE"),
	}

	var err error
	if cfg.Demo, err = boolEnv("KDM_DEMO", false); err != nil {
		return nil, err
	}
	if cfg.SecureCookie, err = boolEnv("KDM_SECURE_COOKIE", true); err != nil {
		return nil, err
	}
	ttl, err := strconv.Atoi(env("KDM_SESSION_TTL_MINUTES", "60"))
	if err != nil || ttl <= 0 {
		return nil, fmt.Errorf("KDM_SESSION_TTL_MINUTES must be a positive integer")
	}
	cfg.SessionTTL = time.Duration(ttl) * time.Minute

	if cfg.Demo {
		applyDemoDefaults(cfg)
	}
	return cfg, cfg.validate()
}

// demoPasswordHash is the bcrypt hash of "demo". Used only when KDM_DEMO=true.
const demoPasswordHash = "$2a$10$l7byxJxR.82XAjKGLZplu.kRVKIVTTtzp3yrHX9/PrQe3S6Pbo7yC"

func applyDemoDefaults(cfg *Config) {
	if cfg.AdminPasswordHash == "" {
		cfg.AdminPasswordHash = demoPasswordHash
	}
	if len(cfg.JWTSecret) == 0 {
		cfg.JWTSecret = []byte("demo-only-insecure-secret-do-not-use-in-production")
	}
	if os.Getenv("KDM_NAMESPACES") == "" {
		cfg.Namespaces = []string{"production", "staging", "development"}
	}
}

func (c *Config) validate() error {
	var errs []error
	if c.AdminPasswordHash == "" {
		errs = append(errs, errors.New("KDM_ADMIN_PASSWORD_HASH is required"))
	}
	if len(c.JWTSecret) < 32 {
		errs = append(errs, errors.New("KDM_JWT_SECRET must be at least 32 bytes"))
	}
	if len(c.Namespaces) == 0 {
		errs = append(errs, errors.New("KDM_NAMESPACES must list at least one namespace"))
	}
	return errors.Join(errs...)
}

// NamespaceAllowed reports whether ns is one of the managed namespaces.
func (c *Config) NamespaceAllowed(ns string) bool {
	for _, n := range c.Namespaces {
		if n == ns {
			return true
		}
	}
	return false
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func boolEnv(key string, def bool) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", key)
	}
	return b, nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
