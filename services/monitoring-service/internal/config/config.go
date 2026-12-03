package config

import (
	"os"
	"strconv"
)

// Config holds runtime configuration for monitoring-service.
type Config struct {
	Port                 string
	WindowSize           int
	PSIBuckets           int
	PSIWarningThreshold  float64
	PSICriticalThreshold float64
	DefaultModelVersion  string
}

// Load reads configuration from environment variables with safe defaults.
func Load() Config {
	return Config{
		Port:                 getEnv("PORT", "8088"),
		WindowSize:           getEnvInt("MONITORING_WINDOW_SIZE", 1000),
		PSIBuckets:           getEnvInt("MONITORING_PSI_BUCKETS", 10),
		PSIWarningThreshold:  getEnvFloat("PSI_WARNING_THRESHOLD", 0.10),
		PSICriticalThreshold: getEnvFloat("PSI_CRITICAL_THRESHOLD", 0.25),
		DefaultModelVersion:  getEnv("MODEL_VERSION", "xgboost-calibrator-onnx-v1"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func getEnvFloat(key string, fallback float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(v, 64)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}
