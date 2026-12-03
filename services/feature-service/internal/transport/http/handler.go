package http

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/fraudguard/feature-service/internal/domain"
	"github.com/fraudguard/feature-service/internal/service"
)

// Handler exposes HTTP endpoints for feature extraction and profile inspection.
type Handler struct {
	svc    *service.FeatureService
	logger *slog.Logger
}

// NewHandler creates a new HTTP Handler.
func NewHandler(svc *service.FeatureService, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// Health responds with liveness status.
func (h *Handler) Health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "feature-service",
	})
}

// Extract computes real-time features for a transaction payload.
func (h *Handler) Extract(w http.ResponseWriter, r *http.Request) {
	var req domain.FeatureRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}
	if req.Transaction.TransactionID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "transaction.transaction_id is required"})
		return
	}

	resp := h.svc.ExtractFeatures(r.Context(), req.Transaction)
	writeJSON(w, http.StatusOK, resp)
}

// Ingest allows synchronous REST ingestion of a transaction to update velocity state.
func (h *Handler) Ingest(w http.ResponseWriter, r *http.Request) {
	var tx domain.TransactionInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&tx); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}
	if tx.CardToken == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "card_token is required"})
		return
	}

	h.svc.IngestTransactionEvent(r.Context(), tx)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "ingested"})
}

// GetProfile returns the current velocity and history profile for a card token.
func (h *Handler) GetProfile(w http.ResponseWriter, r *http.Request) {
	cardToken := r.PathValue("card_token")
	profile, ok := h.svc.GetCardProfile(cardToken)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "card profile not found"})
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
