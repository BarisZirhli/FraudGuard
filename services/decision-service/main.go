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

	"github.com/fraudguard/decision-service/internal/domain"
	"github.com/fraudguard/decision-service/internal/infrastructure/grpcclient"
	"github.com/fraudguard/decision-service/internal/service"
	grpctransport "github.com/fraudguard/decision-service/internal/transport/grpc"
	httptransport "github.com/fraudguard/decision-service/internal/transport/http"
	fraudguardv1 "github.com/fraudguard/proto/v1"
	"google.golang.org/grpc"
)

func main() {
	port := envOr("PORT", "8084")
	grpcPort := envOr("GRPC_PORT", "9084")
	ruleAddr := envOr("RULE_ENGINE_GRPC_ADDR", "rule-engine:9082")
	featureAddr := envOr("FEATURE_SERVICE_GRPC_ADDR", "feature-service:9083")
	scoringAddr := envOr("SCORING_SERVICE_GRPC_ADDR", "scoring-service:9089")

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	clients, err := grpcclient.New(ruleAddr, featureAddr, scoringAddr)
	if err != nil {
		logger.Error("failed to initialize gRPC downstream clients", "error", err)
		os.Exit(1)
	}
	defer clients.Close()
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

	grpcLis, err := net.Listen("tcp", ":"+grpcPort)
	if err != nil {
		logger.Error("failed to listen for gRPC", "port", grpcPort, "error", err)
		os.Exit(1)
	}
	grpcSrv := grpc.NewServer()
	fraudguardv1.RegisterDecisionServiceServer(grpcSrv, grpctransport.NewServer(decisionSvc))

	go func() {
		logger.Info("decision-service HTTP listening", "port", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	go func() {
		logger.Info("decision-service gRPC listening", "port", grpcPort)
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
	logger.Info("decision-service stopped")
}

func envOr(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
