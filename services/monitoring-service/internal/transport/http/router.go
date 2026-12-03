package http

import "net/http"

// NewRouter registers all monitoring-service HTTP endpoints.
func NewRouter(h *Handler) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", h.Health)
	mux.HandleFunc("GET /metrics", h.PrometheusMetrics)
	mux.HandleFunc("GET /api/v1/metrics/summary", h.Summary)
	mux.HandleFunc("GET /api/v1/metrics/drift", h.Drift)
	mux.HandleFunc("POST /api/v1/metrics/events", h.RecordEvent)
	mux.HandleFunc("POST /api/v1/metrics/baseline", h.SetBaseline)

	return mux
}
