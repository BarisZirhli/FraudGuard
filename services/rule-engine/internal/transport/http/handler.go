package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/fraudguard/rule-engine/internal/domain"
	"github.com/fraudguard/rule-engine/internal/repository/memory"
	"github.com/fraudguard/rule-engine/internal/service"
)

// Handler exposes HTTP endpoints for the rule-engine service.
type Handler struct {
	evaluator  *service.RuleEvaluator
	management *service.RuleManagementService
}

// NewHandler creates an HTTP Handler wired to the service layer.
func NewHandler(evaluator *service.RuleEvaluator, management *service.RuleManagementService) *Handler {
	return &Handler{
		evaluator:  evaluator,
		management: management,
	}
}

func (h *Handler) Health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "rule-engine",
	})
}

func (h *Handler) Evaluate(w http.ResponseWriter, r *http.Request) {
	var req domain.EvaluationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if req.Transaction.TransactionID == "" {
		writeError(w, http.StatusBadRequest, "transaction.transaction_id is required")
		return
	}

	res, err := h.evaluator.Evaluate(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) ListRules(w http.ResponseWriter, r *http.Request) {
	rules, err := h.management.ListRules(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

func (h *Handler) UpsertRule(w http.ResponseWriter, r *http.Request) {
	var rule domain.Rule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	saved, err := h.management.UpsertRule(r.Context(), rule)
	if err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *Handler) PatchRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	updated, err := h.management.SetRuleEnabled(r.Context(), id, body.Enabled)
	if err != nil {
		switch {
		case errors.Is(err, memory.ErrRuleNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, service.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *Handler) ListBlocklist(w http.ResponseWriter, r *http.Request) {
	entries, err := h.management.ListBlocklist(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (h *Handler) AddBlocklistEntry(w http.ResponseWriter, r *http.Request) {
	var entry domain.BlocklistEntry
	if err := json.NewDecoder(r.Body).Decode(&entry); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	saved, err := h.management.AddBlocklistEntry(r.Context(), entry)
	if err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (h *Handler) RemoveBlocklistEntry(w http.ResponseWriter, r *http.Request) {
	bType := domain.BlocklistType(r.PathValue("type"))
	value := r.PathValue("value")
	if err := h.management.RemoveBlocklistEntry(r.Context(), bType, value); err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
