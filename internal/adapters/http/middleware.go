package httpadapter

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/prometheus/client_golang/prometheus"
)

const sessionCookieName = "komunikasi_session"

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func newObservabilityMiddleware(logger *slog.Logger, reg *prometheus.Registry) func(http.Handler) http.Handler {
	reqTotal := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "komunikasi_http_requests_total",
			Help: "Total HTTP requests served by komunikasi.",
		},
		[]string{"method", "status"},
	)
	reqDuration := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "komunikasi_http_request_duration_seconds",
			Help:    "HTTP request latency distribution.",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"method"},
	)
	reg.MustRegister(reqTotal, reqDuration)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			dur := time.Since(start)
			reqTotal.WithLabelValues(r.Method, strconv.Itoa(rec.status)).Inc()
			reqDuration.WithLabelValues(r.Method).Observe(dur.Seconds())

			logger.Info("http_request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", dur.Milliseconds(),
			)
		})
	}
}

// cors lets browser-based Mastodon clients (Elk, Phanpy, …) call the API from other
// origins. Credentials are never allowed, so cookies are not sent cross-origin: only
// bearer tokens work there.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/") || p == "/oauth/token" || p == "/oauth/revoke" ||
			strings.HasPrefix(p, "/.well-known/") || strings.HasPrefix(p, "/nodeinfo/") {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", "*")
			h.Set("Access-Control-Expose-Headers", "Link")
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key")
				h.Set("Access-Control-Max-Age", "86400")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// securityHeaders adds conservative defaults to every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	writeJSONWithContentType(w, status, "application/json; charset=utf-8", payload)
}

func writeJSONWithContentType(w http.ResponseWriter, status int, contentType string, payload any) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, domerrors.ErrValidation):
		status = http.StatusBadRequest
	case errors.Is(err, domerrors.ErrUnauthorized):
		status = http.StatusUnauthorized
	case errors.Is(err, domerrors.ErrForbidden):
		status = http.StatusForbidden
	case errors.Is(err, domerrors.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, domerrors.ErrConflict):
		status = http.StatusConflict
	}

	msg := err.Error()
	if status == http.StatusInternalServerError {
		slog.Error("internal_error", "error", err)
		msg = "internal server error"
	}
	writeJSON(w, status, map[string]string{"error": msg})
}

func setSessionCookie(w http.ResponseWriter, token string, expires time.Time, isProd bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isProd,
	})
}

func clearSessionCookie(w http.ResponseWriter, isProd bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isProd,
	})
}
