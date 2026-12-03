package http

import "net/http"

// NewRouter registers all feature-service HTTP routes.
func NewRouter(h *Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.Health)
	mux.HandleFunc("GET /metrics", metricsHandler("feature-service"))
	mux.HandleFunc("POST /api/v1/features/extract", h.Extract)
	mux.HandleFunc("POST /api/v1/features/ingest", h.Ingest)
	mux.HandleFunc("GET /api/v1/features/profile/{card_token}", h.GetProfile)
	return mux
}
