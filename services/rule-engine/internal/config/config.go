package config

import "os"

// Config holds runtime configuration for the rule-engine service.
type Config struct {
	Port      string
	GRPCPort  string
	RedisHost string
	RedisPort string
	LogLevel  string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() Config {
	return Config{
		Port:      getEnv("PORT", getEnv("RULE_ENGINE_PORT", "8082")),
		GRPCPort:  getEnv("GRPC_PORT", "9082"),
		RedisHost: getEnv("REDIS_HOST", "localhost"),
		RedisPort: getEnv("REDIS_PORT", "6379"),
		LogLevel:  getEnv("LOG_LEVEL", "info"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
