package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"syscall"
	"time"
)

// AuditEvent represents a flagged or declined transaction record for the Audit Dashboard.
type AuditEvent struct {
	TransactionID  string   `json:"transaction_id"`
	CardToken      string   `json:"card_token"`
	AmountTRY      float64  `json:"amount_try"`
	Channel        string   `json:"channel"`
	MerchantCountry string  `json:"merchant_country"`
	IPCountry      string   `json:"ip_country"`
	Gate           string   `json:"gate"`
	Tier           string   `json:"tier"`
	Decision       string   `json:"decision"`
	MLScore        *float64 `json:"ml_score"`
	TriggeredRules []string `json:"triggered_rules"`
	AnalystLabel   string   `json:"analyst_label"`
	CreatedAt      string   `json:"created_at"`
}

// AuditBroker stores recent audit events and broadcasts live updates to SSE subscribers.
type AuditBroker struct {
	mu          sync.RWMutex
	events      []AuditEvent
	maxEvents   int
	subscribers map[chan AuditEvent]struct{}
}

func NewAuditBroker(maxEvents int) *AuditBroker {
	if maxEvents <= 0 {
		maxEvents = 200
	}
	return &AuditBroker{
		events:      make([]AuditEvent, 0, maxEvents),
		maxEvents:   maxEvents,
		subscribers: make(map[chan AuditEvent]struct{}),
	}
}

func (b *AuditBroker) Publish(ev AuditEvent) {
	if ev.AnalystLabel == "" {
		ev.AnalystLabel = "PENDING"
	}
	if ev.CreatedAt == "" {
		ev.CreatedAt = time.Now().UTC().Format("15:04:05")
	}

	b.mu.Lock()
	b.events = append([]AuditEvent{ev}, b.events...)
	if len(b.events) > b.maxEvents {
		b.events = b.events[:b.maxEvents]
	}
	subs := make([]chan AuditEvent, 0, len(b.subscribers))
	for ch := range b.subscribers {
		subs = append(subs, ch)
	}
	b.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
			// Drop slow subscriber frame instead of blocking ingestion.
		}
	}
}

func (b *AuditBroker) List(limit int) []AuditEvent {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if limit <= 0 || limit > len(b.events) {
		limit = len(b.events)
	}
	out := make([]AuditEvent, limit)
	copy(out, b.events[:limit])
	return out
}

func (b *AuditBroker) Subscribe() (<-chan AuditEvent, func()) {
	ch := make(chan AuditEvent, 32)
	b.mu.Lock()
	b.subscribers[ch] = struct{}{}
	b.mu.Unlock()

	return ch, func() {
		b.mu.Lock()
		delete(b.subscribers, ch)
		close(ch)
		b.mu.Unlock()
	}
}

var serviceStartTime = time.Now()

func newRouter(broker *AuditBroker, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":  "ok",
			"service": "audit-service",
		})
	})

	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		uptime := time.Since(serviceStartTime).Seconds()

		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w,
			"# HELP fraudguard_service_up Whether the service is up (1 = up).\n"+
				"# TYPE fraudguard_service_up gauge\n"+
				"fraudguard_service_up{service=\"audit-service\"} 1\n"+
				"# HELP fraudguard_service_uptime_seconds Service uptime in seconds.\n"+
				"# TYPE fraudguard_service_uptime_seconds gauge\n"+
				"fraudguard_service_uptime_seconds{service=\"audit-service\"} %.3f\n"+
				"# HELP go_goroutines Number of goroutines that currently exist.\n"+
				"# TYPE go_goroutines gauge\n"+
				"go_goroutines %d\n"+
				"# HELP go_memstats_alloc_bytes Number of bytes allocated and still in use.\n"+
				"# TYPE go_memstats_alloc_bytes gauge\n"+
				"go_memstats_alloc_bytes %d\n",
			uptime, runtime.NumGoroutine(), mem.Alloc,
		)
	})

	mux.HandleFunc("GET /api/v1/audit/declines", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"items": broker.List(50),
		})
	})

	mux.HandleFunc("POST /api/v1/audit/events", func(w http.ResponseWriter, r *http.Request) {
		var ev AuditEvent
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&ev); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid audit event payload"})
			return
		}
		if ev.TransactionID == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "transaction_id is required"})
			return
		}
		broker.Publish(ev)
		logger.Info("audit event published", "transaction_id", ev.TransactionID, "decision", ev.Decision, "tier", ev.Tier)
		writeJSON(w, http.StatusCreated, ev)
	})

	mux.HandleFunc("GET /api/v1/audit/stream", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")

		ch, unsubscribe := broker.Subscribe()
		defer unsubscribe()

		// Send initial snapshot so the dashboard syncs immediately on connect.
		if snap, err := json.Marshal(map[string]any{"items": broker.List(50)}); err == nil {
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
				_, _ = fmt.Fprintf(w, "event: audit_event\ndata: %s\n\n", payload)
				flusher.Flush()
			case <-keepalive.C:
				_, _ = fmt.Fprint(w, ": keepalive\n\n")
				flusher.Flush()
			}
		}
	})

	return mux
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8086"
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	broker := NewAuditBroker(200)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           newRouter(broker, logger),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("audit-service listening", "port", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
	logger.Info("audit-service stopped")
}
