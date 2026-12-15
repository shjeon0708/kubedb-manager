// Package audit records who did what to which resource.
//
// v0.1 writes audit records as structured log lines (stdout, collected by the
// cluster's log pipeline). The metadata database will store them from v0.2 on;
// callers already go through this interface so that change stays local.
package audit

import (
	"context"
	"log/slog"
)

// Record is one audited action.
type Record struct {
	User   string
	Action string // e.g. database.create
	Target string // e.g. production/orders
	Result string // success or the error code
	Remote string
}

// Logger writes audit records.
type Logger interface {
	Log(ctx context.Context, r Record)
}

// SlogLogger writes records through slog with an "audit" marker.
type SlogLogger struct{ L *slog.Logger }

// Log writes one record. It never includes request bodies, which may contain secrets.
func (s SlogLogger) Log(ctx context.Context, r Record) {
	s.L.LogAttrs(ctx, slog.LevelInfo, "audit",
		slog.Bool("audit", true),
		slog.String("user", r.User),
		slog.String("action", r.Action),
		slog.String("target", r.Target),
		slog.String("result", r.Result),
		slog.String("remote", r.Remote),
	)
}
