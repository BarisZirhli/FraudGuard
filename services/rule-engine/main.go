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

	"github.com/fraudguard/rule-engine/internal/config"
	"github.com/fraudguard/rule-engine/internal/repository/memory"
	"github.com/fraudguard/rule-engine/internal/service"
	httptransport "github.com/fraudguard/rule-engine/internal/transport/http"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	// Repository layer
	ruleRepo := memory.NewRuleRepository()
	blocklistRepo := memory.NewBlocklistRepository()

	// Service layer
	evaluator := service.NewRuleEvaluator(ruleRepo, blocklistRepo)
	management := service.NewRuleManagementService(ruleRepo, blocklistRepo)

	// Transport layer
	handler := httptransport.NewHandler(evaluator, management)
	router := httptransport.NewRouter(handler, logger)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("rule-engine listening", "port", cfg.Port)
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
	logger.Info("rule-engine stopped")
}
