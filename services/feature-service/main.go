package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/fraudguard/feature-service/internal/config"
	"github.com/fraudguard/feature-service/internal/infrastructure/rabbitmq"
	"github.com/fraudguard/feature-service/internal/service"
	grpctransport "github.com/fraudguard/feature-service/internal/transport/grpc"
	httptransport "github.com/fraudguard/feature-service/internal/transport/http"
	fraudguardv1 "github.com/fraudguard/proto/v1"
	"google.golang.org/grpc"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	svc := service.NewFeatureService()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	rabbitmq.StartTransactionConsumer(ctx, cfg.RabbitMQURL, cfg.RabbitMQExchange, svc, logger)

	grpcLis, err := net.Listen("tcp", ":"+cfg.GRPCPort)
	if err != nil {
		logger.Error("failed to listen on grpc port", "port", cfg.GRPCPort, "error", err)
		os.Exit(1)
	}
	grpcSrv := grpc.NewServer()
	fraudguardv1.RegisterFeatureServiceServer(grpcSrv, grpctransport.NewServer(svc))

	go func() {
		logger.Info("feature-service gRPC listening", "port", cfg.GRPCPort)
		if err := grpcSrv.Serve(grpcLis); err != nil {
			logger.Error("gRPC server failed", "error", err)
			os.Exit(1)
		}
	}()

	httpSrv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           httptransport.NewRouter(httptransport.NewHandler(svc, logger)),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("feature-service HTTP listening", "port", cfg.Port)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()

	grpcSrv.GracefulStop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP graceful shutdown failed", "error", err)
	}
	logger.Info("feature-service stopped")
}
