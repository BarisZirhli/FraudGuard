package rabbitmq

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/fraudguard/transaction-service/internal/domain"
	amqp "github.com/rabbitmq/amqp091-go"
)

// UpdateHandler processes inbound verification and label events from RabbitMQ.
type UpdateHandler interface {
	ApplyVerificationResult(ev domain.VerificationCompletedEvent)
	ApplyAnalystLabel(ev domain.LabelSubmittedEvent)
}

// Bus manages resilient RabbitMQ publishing and background event consumption.
type Bus struct {
	amqpURL  string
	exchange string
	logger   *slog.Logger

	mu      sync.Mutex
	conn    *amqp.Connection
	pubChan *amqp.Channel
}

// NewBus constructs a RabbitMQ Bus.
func NewBus(amqpURL, exchange string, logger *slog.Logger) *Bus {
	return &Bus{
		amqpURL:  amqpURL,
		exchange: exchange,
		logger:   logger,
	}
}

// Start launches background connection/consumer loops until ctx is cancelled.
func (b *Bus) Start(ctx context.Context, handler UpdateHandler) {
	go func() {
		for {
			if ctx.Err() != nil {
				return
			}
			if err := b.runSession(ctx, handler); err != nil && ctx.Err() == nil {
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

func (b *Bus) runSession(ctx context.Context, handler UpdateHandler) error {
	conn, err := amqp.Dial(b.amqpURL)
	if err != nil {
		return err
	}
	defer func() {
		b.mu.Lock()
		b.pubChan = nil
		b.conn = nil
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
	b.conn = conn
	b.pubChan = pubCh
	b.mu.Unlock()

	subCh, err := conn.Channel()
	if err != nil {
		return err
	}
	defer subCh.Close()

	q, err := subCh.QueueDeclare("transaction-service.updates", true, false, false, false, nil)
	if err != nil {
		return err
	}
	for _, key := range []string{"verification.completed", "label.submitted"} {
		if err := subCh.QueueBind(q.Name, key, b.exchange, false, nil); err != nil {
			return err
		}
	}

	msgs, err := subCh.Consume(q.Name, "transaction-service", false, false, false, false, nil)
	if err != nil {
		return err
	}

	b.logger.Info("rabbitmq bus connected", "exchange", b.exchange, "queue", q.Name)

	for {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-msgs:
			if !ok {
				return amqp.ErrClosed
			}
			switch msg.RoutingKey {
			case "verification.completed":
				var ev domain.VerificationCompletedEvent
				if err := json.Unmarshal(msg.Body, &ev); err == nil {
					handler.ApplyVerificationResult(ev)
				}
			case "label.submitted":
				var ev domain.LabelSubmittedEvent
				if err := json.Unmarshal(msg.Body, &ev); err == nil {
					handler.ApplyAnalystLabel(ev)
				}
			}
			_ = msg.Ack(false)
		}
	}
}

// Publish emits a JSON event to the topic exchange; degrades gracefully when RabbitMQ is offline.
func (b *Bus) Publish(ctx context.Context, routingKey string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	b.mu.Lock()
	ch := b.pubChan
	b.mu.Unlock()
	if ch == nil {
		b.logger.Debug("rabbitmq offline, skipping publish", "routing_key", routingKey)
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
