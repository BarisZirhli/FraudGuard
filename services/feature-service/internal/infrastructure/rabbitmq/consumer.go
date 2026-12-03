package rabbitmq

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/fraudguard/feature-service/internal/domain"
	"github.com/fraudguard/feature-service/internal/service"
	amqp "github.com/rabbitmq/amqp091-go"
)

// StartTransactionConsumer subscribes to transaction.created events on RabbitMQ
// and updates card velocity profiles in the background. Reconnects automatically on failure.
func StartTransactionConsumer(ctx context.Context, amqpURL, exchange string, svc *service.FeatureService, logger *slog.Logger) {
	go func() {
		for {
			if ctx.Err() != nil {
				return
			}
			if err := consumeLoop(ctx, amqpURL, exchange, svc, logger); err != nil && ctx.Err() == nil {
				logger.Warn("rabbitmq consumer disconnected, retrying", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}()
}

func consumeLoop(ctx context.Context, amqpURL, exchange string, svc *service.FeatureService, logger *slog.Logger) error {
	conn, err := amqp.Dial(amqpURL)
	if err != nil {
		return err
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	defer ch.Close()

	if err := ch.ExchangeDeclare(exchange, "topic", true, false, false, false, nil); err != nil {
		return err
	}

	q, err := ch.QueueDeclare("feature-service.transactions", true, false, false, false, nil)
	if err != nil {
		return err
	}

	if err := ch.QueueBind(q.Name, "transaction.created", exchange, false, nil); err != nil {
		return err
	}

	msgs, err := ch.Consume(q.Name, "feature-service", false, false, false, false, nil)
	if err != nil {
		return err
	}

	logger.Info("rabbitmq consumer connected", "queue", q.Name, "routing_key", "transaction.created")

	for {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-msgs:
			if !ok {
				return amqp.ErrClosed
			}
			var tx domain.TransactionInput
			if err := json.Unmarshal(msg.Body, &tx); err != nil {
				logger.Warn("invalid transaction.created payload", "error", err)
				_ = msg.Nack(false, false)
				continue
			}
			svc.IngestTransactionEvent(ctx, tx)
			_ = msg.Ack(false)
			logger.Info("velocity profile updated from rabbitmq", "transaction_id", tx.TransactionID)
		}
	}
}
