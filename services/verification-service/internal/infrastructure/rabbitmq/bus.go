package rabbitmq

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/fraudguard/verification-service/internal/domain"
	"github.com/fraudguard/verification-service/internal/service"
	amqp "github.com/rabbitmq/amqp091-go"
)

// Bus handles RabbitMQ consumption of decision.completed and publishing of verification.completed.
type Bus struct {
	amqpURL  string
	exchange string
	logger   *slog.Logger

	mu      sync.Mutex
	pubChan *amqp.Channel
}

// NewBus constructs a RabbitMQ Bus.
func NewBus(amqpURL, exchange string, logger *slog.Logger) *Bus {
	return &Bus{amqpURL: amqpURL, exchange: exchange, logger: logger}
}

// Start runs background RabbitMQ connection and consumer loops.
func (b *Bus) Start(ctx context.Context, svc *service.VerificationService) {
	go func() {
		for {
			if ctx.Err() != nil {
				return
			}
			if err := b.runSession(ctx, svc); err != nil && ctx.Err() == nil {
				b.logger.Warn("rabbitmq session ended, retrying", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}()
}

func (b *Bus) runSession(ctx context.Context, svc *service.VerificationService) error {
	conn, err := amqp.Dial(b.amqpURL)
	if err != nil {
		return err
	}
	defer func() {
		b.mu.Lock()
		b.pubChan = nil
		b.mu.Unlock()
		_ = conn.Close()
	}()

	pubCh, err := conn.Channel()
	if err != nil {
		return err
	}
	defer pubCh.Close()

	if err := pubCh.ExchangeDeclare(b.exchange, "topic", true, false, false, false, nil); err != nil {
		return err
	}

	b.mu.Lock()
	b.pubChan = pubCh
	b.mu.Unlock()

	subCh, err := conn.Channel()
	if err != nil {
		return err
	}
	defer subCh.Close()

	q, err := subCh.QueueDeclare("verification-service.decisions", true, false, false, false, nil)
	if err != nil {
		return err
	}
	if err := subCh.QueueBind(q.Name, "decision.completed", b.exchange, false, nil); err != nil {
		return err
	}

	msgs, err := subCh.Consume(q.Name, "verification-service", false, false, false, false, nil)
	if err != nil {
		return err
	}

	b.logger.Info("rabbitmq bus connected", "queue", q.Name, "routing_key", "decision.completed")

	for {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-msgs:
			if !ok {
				return amqp.ErrClosed
			}
			var ev domain.DecisionCompletedEvent
			if err := json.Unmarshal(msg.Body, &ev); err == nil {
				svc.HandleDecisionEvent(ctx, ev)
			}
			_ = msg.Ack(false)
		}
	}
}

// Publish emits a JSON event to RabbitMQ; degrades gracefully if offline.
func (b *Bus) Publish(ctx context.Context, routingKey string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	b.mu.Lock()
	ch := b.pubChan
	b.mu.Unlock()
	if ch == nil {
		return nil
	}

	pubCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	return ch.PublishWithContext(pubCtx, b.exchange, routingKey, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Timestamp:    time.Now().UTC(),
		Body:         body,
	})
}
