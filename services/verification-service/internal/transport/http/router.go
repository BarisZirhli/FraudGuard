package http

import "net/http"

// NewRouter registers all verification-service HTTP routes.
func NewRouter(h *Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.Health)
	mux.HandleFunc("GET /metrics", metricsHandler("verification-service"))
	mux.HandleFunc("GET /api/v1/verifications", h.List)
	mux.HandleFunc("POST /api/v1/verifications", h.CreateChallenge)
	mux.HandleFunc("GET /api/v1/verifications/stream", h.Stream)
	mux.HandleFunc("GET /api/v1/verifications/{id}", h.Get)
	mux.HandleFunc("POST /api/v1/verifications/{id}/verify", h.Verify)
	return mux
}
