package mq

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

type Event struct {
	Type      string    `json:"type"`
	TraceID   string    `json:"trace_id"`   
	ActorID   string    `json:"actor_id"`
	Payload   any       `json:"payload"`
	CreatedAt time.Time `json:"created_at"`
}

type Bus struct {
	conn     *amqp.Connection
	pub      *amqp.Channel
	confirms chan amqp.Confirmation
	exchange string
}

func Dial(ctx context.Context) (*Bus, error) {
	url := fmt.Sprintf("amqp://%s:%s@%s:%s/",
		os.Getenv("RABBITMQ_USER"),
		os.Getenv("RABBITMQ_PASSWORD"),
		os.Getenv("RABBITMQ_HOST"),
		os.Getenv("RABBITMQ_PORT"),
	)
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, fmt.Errorf("amqp dial: %w", err)
	}
	pub, err := conn.Channel()
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("amqp channel: %w", err)
	}
	if err := pub.Confirm(false); err != nil {
		conn.Close()
		return nil, fmt.Errorf("amqp confirm mode: %w", err)
	}
	b := &Bus{
		conn:     conn,
		pub:      pub,
		confirms: pub.NotifyPublish(make(chan amqp.Confirmation, 16)),
		exchange: os.Getenv("RABBITMQ_EXCHANGE"),
	}
	if err := pub.ExchangeDeclare(b.exchange, "topic", true, false, false, false, nil); err != nil {
		conn.Close()
		return nil, fmt.Errorf("exchange declare: %w", err)
	}
	return b, nil
}

func (b *Bus) Publish(ctx context.Context, routingKey string, body []byte) error {
	err := b.pub.PublishWithContext(ctx, b.exchange, routingKey, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Timestamp:    time.Now(),
		Body:         body,
	})
	if err != nil {
		return fmt.Errorf("publish %s: %w", routingKey, err)
	}
	select {
	case c := <-b.confirms:
		if !c.Ack {
			return fmt.Errorf("publish %s: nacked by broker", routingKey)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(3 * time.Second):
		return fmt.Errorf("publish %s: confirm timeout", routingKey)
	}
}

type Handler func(ctx context.Context, ev Event) error

func (b *Bus) Serve(ctx context.Context, queue string, routes map[string]Handler) error {
	keys := make([]string, 0, len(routes))
	for k := range routes {
		keys = append(keys, k)
	}
	q, err := b.pub.QueueDeclare(queue, true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("queue declare %s: %w", queue, err)
	}
	for _, k := range keys {
		if err := b.pub.QueueBind(q.Name, k, b.exchange, false, nil); err != nil {
			return fmt.Errorf("bind %s: %w", k, err)
		}
	}
	deliv, err := b.pub.Consume(q.Name, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume %s: %w", queue, err)
	}
	go func() {
		for d := range deliv {
			var ev Event
			if err := json.Unmarshal(d.Body, &ev); err != nil {
				d.Nack(false, false)
				continue
			}
			h, ok := routes[ev.Type]
			if !ok {
				d.Ack(false)
				continue
			}
			if err := h(ctx, ev); err != nil {
				d.Nack(false, false)
				continue
			}
			d.Ack(false)
		}
	}()
	return nil
}

func (b *Bus) Close() {
	b.pub.Close()
	b.conn.Close()
}
