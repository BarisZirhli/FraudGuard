package http

import (
	"log/slog"
	"net/http"

	"github.com/fraudguard/api-gateway/internal/domain"
)

// NewRouter registers all public API gateway routes and wraps them with middlewares.
func NewRouter(h *Handler, logger *slog.Logger, rateLimitRPS int) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", h.Health)
	mux.HandleFunc("POST /api/v1/transactions/authorize", h.AuthorizeTransaction)

	// Rule Engine routes
	ruleProxy := h.ProxyTo(domain.ServiceRuleEngine)
	mux.HandleFunc("/api/v1/rules", ruleProxy)
	mux.HandleFunc("/api/v1/rules/", ruleProxy)
	mux.HandleFunc("/api/v1/blocklist", ruleProxy)
	mux.HandleFunc("/api/v1/blocklist/", ruleProxy)

	// Downstream service routes
	txProxy := h.ProxyTo(domain.ServiceTransaction)
	mux.HandleFunc("/api/v1/transactions", txProxy)
	mux.HandleFunc("/api/v1/transactions/", txProxy)

	mux.HandleFunc("GET /api/v1/audit/stream", h.StreamTo(domain.ServiceAudit))
	mux.HandleFunc("/api/v1/audit/", h.ProxyTo(domain.ServiceAudit))
	mux.HandleFunc("/api/v1/labels/", h.ProxyTo(domain.ServiceLabel))
	mux.HandleFunc("/api/v1/metrics/", h.ProxyTo(domain.ServiceMonitoring))

	var handler http.Handler = mux
	handler = rateLimitMiddleware(rateLimitRPS, handler)
	handler = loggingMiddleware(logger, handler)
	handler = corsMiddleware(handler)
	handler = requestIDMiddleware(handler)
	handler = recoverMiddleware(logger, handler)
	return handler
}
