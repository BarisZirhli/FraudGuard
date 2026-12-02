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

	"github.com/fraudguard/api-gateway/internal/config"
	"github.com/fraudguard/api-gateway/internal/infrastructure/httpclient"
	"github.com/fraudguard/api-gateway/internal/service"
	httptransport "github.com/fraudguard/api-gateway/internal/transport/http"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	// Infrastructure layer
	downstreamClient := httpclient.New(cfg)

	// Service layer
	gatewayService := service.NewGatewayService(downstreamClient)

	// Transport layer
	handler := httptransport.NewHandler(gatewayService)
	router := httptransport.NewRouter(handler, logger, cfg.RateLimitRPS)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("api-gateway listening", "port", cfg.Port)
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
	logger.Info("api-gateway stopped")
}
