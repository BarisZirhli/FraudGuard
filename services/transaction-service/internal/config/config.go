package config

import "os"

// Config holds runtime configuration for transaction-service.
type Config struct {
	Port                 string
	RabbitMQURL          string
	RabbitMQExchange     string
	AuditServiceURL      string
	MonitoringServiceURL string
}

// Load reads configuration from environment variables with safe defaults.
func Load() Config {
	return Config{
		Port:                 getEnv("PORT", "8081"),
		RabbitMQURL:          getEnv("RABBITMQ_URL", "amqp://fraudguard:fraudguard@localhost:5672/"),
		RabbitMQExchange:     getEnv("RABBITMQ_EXCHANGE", "fraudguard.events"),
		AuditServiceURL:      getEnv("AUDIT_SERVICE_URL", "http://audit-service:8086"),
		MonitoringServiceURL: getEnv("MONITORING_SERVICE_URL", "http://monitoring-service:8088"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
