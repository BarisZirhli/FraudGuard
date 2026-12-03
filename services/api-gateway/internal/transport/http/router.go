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
	mux.HandleFunc("GET /metrics", metricsHandler("api-gateway"))
	mux.HandleFunc("POST /api/v1/transactions/authorize", h.AuthorizeTransaction)

	// Rule Engine routes
	ruleProxy := h.ProxyTo(domain.ServiceRuleEngine)
	mux.HandleFunc("/api/v1/rules", ruleProxy)
	mux.HandleFunc("/api/v1/rules/", ruleProxy)
	mux.HandleFunc("/api/v1/blocklist", ruleProxy)
	mux.HandleFunc("/api/v1/blocklist/", ruleProxy)

	// Downstream service routes
	txProxy := h.ProxyTo(domain.ServiceTransaction)
	mux.HandleFunc("GET /api/v1/transactions/stream", h.StreamTo(domain.ServiceTransaction))
	mux.HandleFunc("/api/v1/transactions", txProxy)
	mux.HandleFunc("/api/v1/transactions/", txProxy)

	mux.HandleFunc("GET /api/v1/audit/stream", h.StreamTo(domain.ServiceAudit))
	mux.HandleFunc("/api/v1/audit/", h.ProxyTo(domain.ServiceAudit))

	labelProxy := h.ProxyTo(domain.ServiceLabel)
	mux.HandleFunc("GET /api/v1/labels/stream", h.StreamTo(domain.ServiceLabel))
	mux.HandleFunc("/api/v1/labels", labelProxy)
	mux.HandleFunc("/api/v1/labels/", labelProxy)

	verProxy := h.ProxyTo(domain.ServiceVerification)
	mux.HandleFunc("GET /api/v1/verifications/stream", h.StreamTo(domain.ServiceVerification))
	mux.HandleFunc("/api/v1/verifications", verProxy)
	mux.HandleFunc("/api/v1/verifications/", verProxy)

	featureProxy := h.ProxyTo(domain.ServiceFeature)
	mux.HandleFunc("/api/v1/features", featureProxy)
	mux.HandleFunc("/api/v1/features/", featureProxy)

	metricsProxy := h.ProxyTo(domain.ServiceMonitoring)
	mux.HandleFunc("/api/v1/metrics", metricsProxy)
	mux.HandleFunc("/api/v1/metrics/", metricsProxy)

	var handler http.Handler = mux
	handler = rateLimitMiddleware(rateLimitRPS, handler)
	handler = loggingMiddleware(logger, handler)
	handler = corsMiddleware(handler)
	handler = requestIDMiddleware(handler)
	handler = recoverMiddleware(logger, handler)
	return handler
}
