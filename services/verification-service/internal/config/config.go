package config

import (
	"os"
	"strconv"
	"time"
)

// Config holds runtime configuration for verification-service.
type Config struct {
	Port             string
	RabbitMQURL      string
	RabbitMQExchange string
	ChallengeTTL     time.Duration
}

// Load reads configuration from environment variables with safe defaults.
func Load() Config {
	ttlSec := 300
	if raw := os.Getenv("CHALLENGE_TTL_SECONDS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			ttlSec = parsed
		}
	}
	return Config{
		Port:             getEnv("PORT", "8085"),
		RabbitMQURL:      getEnv("RABBITMQ_URL", "amqp://fraudguard:fraudguard@localhost:5672/"),
		RabbitMQExchange: getEnv("RABBITMQ_EXCHANGE", "fraudguard.events"),
		ChallengeTTL:     time.Duration(ttlSec) * time.Second,
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
