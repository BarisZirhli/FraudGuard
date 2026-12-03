package http

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/fraudguard/transaction-service/internal/domain"
	"github.com/fraudguard/transaction-service/internal/service"
)

// Handler exposes REST and SSE endpoints for transaction-service.
type Handler struct {
	svc    *service.TransactionService
	logger *slog.Logger
}

// NewHandler creates a new HTTP Handler.
func NewHandler(svc *service.TransactionService, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// Health responds with liveness status.
func (h *Handler) Health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "transaction-service",
	})
}

// Create records a transaction and triggers RabbitMQ + downstream REST notifications.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var tx domain.TransactionRecord
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&tx); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}
	if tx.CardToken == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "card_token is required"})
		return
	}
	rec := h.svc.Record(r.Context(), tx)
	writeJSON(w, http.StatusCreated, rec)
}

// List returns recent transactions with optional card_token, decision, and limit filters.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	items := h.svc.List(q.Get("card_token"), q.Get("decision"), limit)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

// Get returns a single transaction by ID.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tx, ok := h.svc.Get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "transaction not found"})
		return
	}
	writeJSON(w, http.StatusOK, tx)
}

// Stream broadcasts real-time transaction events over Server-Sent Events (SSE).
func (h *Handler) Stream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsubscribe := h.svc.Subscribe()
	defer unsubscribe()

	if snap, err := json.Marshal(map[string]any{"items": h.svc.List("", "", 50)}); err == nil {
		_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", snap)
		flusher.Flush()
	}

	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			payload, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, payload)
			flusher.Flush()
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
