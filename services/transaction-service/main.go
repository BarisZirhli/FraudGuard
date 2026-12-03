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

	"github.com/fraudguard/transaction-service/internal/config"
	"github.com/fraudguard/transaction-service/internal/infrastructure/httpclient"
	"github.com/fraudguard/transaction-service/internal/infrastructure/rabbitmq"
	"github.com/fraudguard/transaction-service/internal/service"
	httptransport "github.com/fraudguard/transaction-service/internal/transport/http"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	bus := rabbitmq.NewBus(cfg.RabbitMQURL, cfg.RabbitMQExchange, logger)
	notifier := httpclient.NewNotifier(cfg.AuditServiceURL, cfg.MonitoringServiceURL)
	svc := service.NewTransactionService(500, bus, notifier, logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	bus.Start(ctx, svc)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           httptransport.NewRouter(httptransport.NewHandler(svc, logger)),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("transaction-service listening", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
	logger.Info("transaction-service stopped")
}
