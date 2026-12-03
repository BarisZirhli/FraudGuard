package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/fraudguard/label-service/internal/domain"
	"github.com/fraudguard/label-service/internal/service"
)

// Handler exposes REST and SSE endpoints for label-service.
type Handler struct {
	svc    *service.LabelService
	logger *slog.Logger
}

// NewHandler constructs an HTTP Handler.
func NewHandler(svc *service.LabelService, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// Health responds with liveness status.
func (h *Handler) Health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "label-service",
	})
}

// Submit records an analyst or system label.
func (h *Handler) Submit(w http.ResponseWriter, r *http.Request) {
	var req domain.SubmitLabelRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}

	rec, err := h.svc.Submit(r.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrTransactionIDReq) || errors.Is(err, service.ErrInvalidLabel) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		h.logger.Error("failed to submit label", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	writeJSON(w, http.StatusCreated, rec)
}

// List returns recent labels.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	items := h.svc.List(q.Get("label"), limit)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

// GetByTransaction returns the label for a given transaction ID.
func (h *Handler) GetByTransaction(w http.ResponseWriter, r *http.Request) {
	txID := r.PathValue("transaction_id")
	rec, ok := h.svc.GetByTransaction(txID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "label not found"})
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// Stats returns aggregate label statistics.
func (h *Handler) Stats(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.Stats())
}

// Stream broadcasts live label events over Server-Sent Events (SSE).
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

	if snap, err := json.Marshal(map[string]any{"items": h.svc.List("", 50)}); err == nil {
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
