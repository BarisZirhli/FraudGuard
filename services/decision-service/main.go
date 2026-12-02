package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/fraudguard/decision-service/internal/domain"
	"github.com/fraudguard/decision-service/internal/infrastructure/httpclient"
	"github.com/fraudguard/decision-service/internal/service"
	httptransport "github.com/fraudguard/decision-service/internal/transport/http"
)

func main() {
	port := envOr("PORT", "8084")
	ruleURL := envOr("RULE_ENGINE_URL", "http://rule-engine:8082")
	featureURL := envOr("FEATURE_SERVICE_URL", "http://feature-service:8083")
	scoringURL := envOr("SCORING_SERVICE_URL", "http://scoring-service:8089")

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	clients := httpclient.New(ruleURL, featureURL, scoringURL)
	idemStore := domain.NewMemoryIdempotencyStore(5 * time.Minute)
	cb := domain.NewCircuitBreaker(5, 15*time.Second)

	decisionSvc := service.NewDecisionService(
		clients,
		clients,
		clients,
		idemStore,
		cb,
		service.DefaultTimeouts(),
		logger,
	)

	handler := httptransport.NewHandler(decisionSvc)
	router := httptransport.NewRouter(handler, logger)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("decision-service listening", "port", port)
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
	logger.Info("decision-service stopped")
}

func envOr(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
