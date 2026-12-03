package config

import (
	"os"
	"strconv"
	"time"
)

// Config holds runtime configuration for the api-gateway service.
type Config struct {
	Port                    string
	DecisionServiceURL      string
	DecisionServiceGRPCAddr string
	TransactionServiceURL   string
	RuleEngineURL         string
	ScoringServiceURL     string
	AuditServiceURL       string
	LabelServiceURL         string
	MonitoringServiceURL    string
	VerificationServiceURL  string
	FeatureServiceURL       string
	RequestTimeout        time.Duration
	RateLimitRPS          int
}

// Load reads api-gateway configuration from environment variables with Docker-friendly defaults.
func Load() Config {
	return Config{
		Port:                    getEnv("PORT", getEnv("API_GATEWAY_PORT", "8080")),
		DecisionServiceURL:      getEnv("DECISION_SERVICE_URL", "http://decision-service:8084"),
		DecisionServiceGRPCAddr: getEnv("DECISION_SERVICE_GRPC_ADDR", "decision-service:9084"),
		TransactionServiceURL:   getEnv("TRANSACTION_SERVICE_URL", "http://transaction-service:8081"),
		RuleEngineURL:         getEnv("RULE_ENGINE_URL", "http://rule-engine:8082"),
		ScoringServiceURL:     getEnv("SCORING_SERVICE_URL", "http://scoring-service:8089"),
		AuditServiceURL:       getEnv("AUDIT_SERVICE_URL", "http://audit-service:8086"),
		LabelServiceURL:         getEnv("LABEL_SERVICE_URL", "http://label-service:8087"),
		MonitoringServiceURL:    getEnv("MONITORING_SERVICE_URL", "http://monitoring-service:8088"),
		VerificationServiceURL:  getEnv("VERIFICATION_SERVICE_URL", "http://verification-service:8085"),
		FeatureServiceURL:       getEnv("FEATURE_SERVICE_URL", "http://feature-service:8083"),
		RequestTimeout:        time.Duration(getEnvInt("REQUEST_TIMEOUT_MS", 3000)) * time.Millisecond,
		RateLimitRPS:          getEnvInt("RATE_LIMIT_RPS", 100),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}
