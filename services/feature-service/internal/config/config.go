package config

import "os"

// Config holds runtime configuration for feature-service.
type Config struct {
	Port             string
	GRPCPort         string
	RabbitMQURL      string
	RabbitMQExchange string
}

// Load reads configuration from environment variables with safe defaults.
func Load() Config {
	return Config{
		Port:             getEnv("PORT", "8083"),
		GRPCPort:         getEnv("GRPC_PORT", "9083"),
		RabbitMQURL:      getEnv("RABBITMQ_URL", "amqp://fraudguard:fraudguard@localhost:5672/"),
		RabbitMQExchange: getEnv("RABBITMQ_EXCHANGE", "fraudguard.events"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
