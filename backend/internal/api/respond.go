package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
)

// maxBody caps request bodies; no request legitimately needs more.
const maxBody = 1 << 20

type errorBody struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Fields  map[string]string `json:"fields,omitempty"`
	} `json:"error"`
}

var kindToHTTP = map[apperr.Kind]struct {
	status int
	code   string
}{
	apperr.Internal:    {http.StatusInternalServerError, "internal"},
	apperr.Invalid:     {http.StatusUnprocessableEntity, "invalid"},
	apperr.NotFound:    {http.StatusNotFound, "not_found"},
	apperr.Conflict:    {http.StatusConflict, "conflict"},
	apperr.Forbidden:   {http.StatusForbidden, "forbidden"},
	apperr.Unavailable: {http.StatusServiceUnavailable, "unavailable"},
	apperr.Upstream:    {http.StatusBadGateway, "upstream"},
	apperr.BadRequest:  {http.StatusBadRequest, "bad_request"},
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError sends the user-facing message; the underlying cause is only logged.
func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	e := apperr.As(err)
	m := kindToHTTP[e.Kind]
	if e.Kind == apperr.Internal || e.Kind == apperr.Upstream {
		s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	}
	var b errorBody
	b.Error.Code, b.Error.Message, b.Error.Fields = m.code, e.Message, e.Fields
	writeJSON(w, m.status, b)
}

// decode reads a JSON body. Mutating requests must be application/json: a cross-site
// HTML form cannot send that type, which together with SameSite cookies blocks CSRF.
func decode(r *http.Request, v any) error {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		return apperr.New(apperr.BadRequest, "Content-Type must be application/json")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var syn *json.SyntaxError
		if errors.As(err, &syn) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return apperr.New(apperr.BadRequest, "Malformed JSON body")
		}
		return apperr.New(apperr.BadRequest, "Invalid request body: %s", err.Error())
	}
	return nil
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			return
		}
		log.Info("http", "method", r.Method, "path", r.URL.Path, "status", rec.status)
	})
}

func recoverPanics(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				log.Error("panic", "path", r.URL.Path, "panic", v)
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": map[string]string{"code": "internal", "message": "Internal error"}})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
