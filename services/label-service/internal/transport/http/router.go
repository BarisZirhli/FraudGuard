package http

import "net/http"

// NewRouter registers all label-service HTTP routes.
func NewRouter(h *Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.Health)
	mux.HandleFunc("GET /metrics", metricsHandler("label-service"))
	mux.HandleFunc("GET /api/v1/labels", h.List)
	mux.HandleFunc("GET /api/v1/labels/", h.List)
	mux.HandleFunc("POST /api/v1/labels", h.Submit)
	mux.HandleFunc("POST /api/v1/labels/", h.Submit)
	mux.HandleFunc("GET /api/v1/labels/stats", h.Stats)
	mux.HandleFunc("GET /api/v1/labels/stream", h.Stream)
	mux.HandleFunc("GET /api/v1/labels/{transaction_id}", h.GetByTransaction)
	return mux
}
