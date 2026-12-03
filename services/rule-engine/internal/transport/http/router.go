package http

import (
	"log/slog"
	"net/http"
	"time"
)

// NewRouter registers all rule-engine HTTP routes and wraps them with logging and recovery middleware.
func NewRouter(h *Handler, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.Health)
	mux.HandleFunc("GET /metrics", metricsHandler("rule-engine"))
	mux.HandleFunc("POST /api/v1/rules/evaluate", h.Evaluate)
	mux.HandleFunc("GET /api/v1/rules", h.ListRules)
	mux.HandleFunc("POST /api/v1/rules", h.UpsertRule)
	mux.HandleFunc("PATCH /api/v1/rules/{id}", h.PatchRule)
	mux.HandleFunc("GET /api/v1/blocklist", h.ListBlocklist)
	mux.HandleFunc("POST /api/v1/blocklist", h.AddBlocklistEntry)
	mux.HandleFunc("DELETE /api/v1/blocklist/{type}/{value}", h.RemoveBlocklistEntry)

	return recoverMiddleware(logger, loggingMiddleware(logger, mux))
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func loggingMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		logger.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

func recoverMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error("panic recovered", "panic", rec, "path", r.URL.Path)
				writeError(w, http.StatusInternalServerError, "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
