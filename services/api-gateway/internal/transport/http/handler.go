package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/fraudguard/api-gateway/internal/domain"
	"github.com/fraudguard/api-gateway/internal/service"
)

// Handler exposes public HTTP endpoints for FraudGuard.
type Handler struct {
	gateway *service.GatewayService
}

// NewHandler creates an HTTP Handler wired to the GatewayService.
func NewHandler(gateway *service.GatewayService) *Handler {
	return &Handler{gateway: gateway}
}

func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	deep := r.URL.Query().Get("deep") == "true"
	res := h.gateway.Health(r.Context(), deep)
	status := http.StatusOK
	if res.Status != "ok" {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, res)
}

func (h *Handler) AuthorizeTransaction(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	resp, err := h.gateway.AuthorizeTransaction(r.Context(), body, r.Header)
	if err != nil {
		if errors.Is(err, service.ErrValidation) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeDownstream(w, resp)
}

// ProxyTo creates a handler that forwards requests verbatim to the target downstream service.
func (h *Handler) ProxyTo(target domain.ServiceName) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := readBody(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read request body")
			return
		}

		path := r.URL.Path
		if r.URL.RawQuery != "" {
			path += "?" + r.URL.RawQuery
		}

		resp, err := h.gateway.Proxy(r.Context(), target, r.Method, path, body, r.Header)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeDownstream(w, resp)
	}
}

type sseStreamer interface {
	Stream(ctx context.Context, service domain.ServiceName, path string, w http.ResponseWriter, r *http.Request) error
}

// StreamTo proxies Server-Sent Events (SSE) streams without buffering.
func (h *Handler) StreamTo(target domain.ServiceName) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if streamer, ok := h.gateway.Client().(sseStreamer); ok {
			if err := streamer.Stream(r.Context(), target, r.URL.Path, w, r); err != nil {
				writeError(w, http.StatusBadGateway, err.Error())
			}
			return
		}
		h.ProxyTo(target)(w, r)
	}
}

func readBody(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	return io.ReadAll(io.LimitReader(r.Body, 4<<20))
}

func writeDownstream(w http.ResponseWriter, resp domain.DownstreamResponse) {
	if resp.ContentType != "" {
		w.Header().Set("Content-Type", resp.ContentType)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(resp.Body)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
