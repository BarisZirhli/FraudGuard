package http

import "net/http"

// NewRouter registers all transaction-service HTTP endpoints.
func NewRouter(h *Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.Health)
	mux.HandleFunc("GET /metrics", metricsHandler("transaction-service"))
	mux.HandleFunc("GET /api/v1/transactions", h.List)
	mux.HandleFunc("POST /api/v1/transactions", h.Create)
	mux.HandleFunc("GET /api/v1/transactions/stream", h.Stream)
	mux.HandleFunc("GET /api/v1/transactions/{id}", h.Get)
	return mux
}
