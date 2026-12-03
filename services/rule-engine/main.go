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

	fraudguardv1 "github.com/fraudguard/proto/v1"
	"github.com/fraudguard/rule-engine/internal/config"
	"github.com/fraudguard/rule-engine/internal/repository/memory"
	"github.com/fraudguard/rule-engine/internal/service"
	grpctransport "github.com/fraudguard/rule-engine/internal/transport/grpc"
	httptransport "github.com/fraudguard/rule-engine/internal/transport/http"
	"google.golang.org/grpc"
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

	// Transport layer (HTTP + gRPC)
	handler := httptransport.NewHandler(evaluator, management)
	router := httptransport.NewRouter(handler, logger)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	grpcLis, err := net.Listen("tcp", ":"+cfg.GRPCPort)
	if err != nil {
		logger.Error("failed to listen for gRPC", "port", cfg.GRPCPort, "error", err)
		os.Exit(1)
	}
	grpcSrv := grpc.NewServer()
	fraudguardv1.RegisterRuleEngineServiceServer(grpcSrv, grpctransport.NewServer(evaluator))

	go func() {
		logger.Info("rule-engine HTTP listening", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	go func() {
		logger.Info("rule-engine gRPC listening", "port", cfg.GRPCPort)
		if err := grpcSrv.Serve(grpcLis); err != nil {
			logger.Error("gRPC server failed", "error", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	grpcSrv.GracefulStop()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
	logger.Info("rule-engine stopped")
}
