package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/fraudguard/verification-service/internal/domain"
	"github.com/fraudguard/verification-service/internal/service"
)

// Handler exposes REST and SSE endpoints for verification-service.
type Handler struct {
	svc    *service.VerificationService
	logger *slog.Logger
}

// NewHandler constructs an HTTP Handler.
func NewHandler(svc *service.VerificationService, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// Health responds with liveness status.
func (h *Handler) Health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "verification-service",
	})
}

// CreateChallenge creates a new step-up verification challenge.
func (h *Handler) CreateChallenge(w http.ResponseWriter, r *http.Request) {
	var req domain.CreateChallengeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}
	if req.TransactionID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "transaction_id is required"})
		return
	}
	ch := h.svc.CreateChallenge(r.Context(), req)
	writeJSON(w, http.StatusCreated, ch)
}

// List returns recent verification challenges.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	items := h.svc.List(q.Get("status"), limit)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

// Get returns a single verification challenge by ID.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ch, ok := h.svc.Get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "verification challenge not found"})
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

// Verify resolves a pending challenge via OTP or explicit approval.
func (h *Handler) Verify(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req domain.VerifyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}

	ch, err := h.svc.Verify(r.Context(), id, req)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrChallengeNotFound):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		case errors.Is(err, service.ErrAlreadyResolved):
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		case errors.Is(err, service.ErrChallengeExpired):
			writeJSON(w, http.StatusGone, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		}
		return
	}

	writeJSON(w, http.StatusOK, ch)
}

// Stream broadcasts live step-up verification challenges over Server-Sent Events (SSE).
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
