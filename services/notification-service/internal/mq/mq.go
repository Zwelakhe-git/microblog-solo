// Package mq — подключение к RabbitMQ. Основа — пакет mq команды (post-service,
// media-service): тот же формат события и тот же topic exchange. Отличия в Serve:
//   - временная ошибка обработчика (например, БД недоступна) возвращает сообщение
//     в очередь, а не выбрасывает его — иначе уведомление потеряется;
//   - ошибка с ErrPermanent (кривое событие) выбрасывается сразу, без повторов;
//   - если соединение с брокером оборвалось, Serve сообщает об этом через канал,
//     и сервис завершается: Kubernetes перезапустит под и он переподключится.
package mq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Event — сообщение в exchange (тот же JSON, что публикует post-service).
type Event struct {
	Type      string          `json:"type"`
	TraceID   string          `json:"trace_id"`
	ActorID   string          `json:"actor_id"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
}

// ErrPermanent — повторная обработка не поможет (кривой payload, неизвестный статус).
var ErrPermanent = errors.New("permanent event error")

type Handler func(ctx context.Context, ev Event) error

type Bus struct {
	conn     *amqp.Connection
	ch       *amqp.Channel
	exchange string
}

// Dial подключается по RABBITMQ_HOST/PORT/USER/PASSWORD и объявляет RABBITMQ_EXCHANGE.
func Dial() (*Bus, error) {
	url := fmt.Sprintf("amqp://%s:%s@%s:%s/",
		os.Getenv("RABBITMQ_USER"), os.Getenv("RABBITMQ_PASSWORD"),
		os.Getenv("RABBITMQ_HOST"), os.Getenv("RABBITMQ_PORT"))
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, fmt.Errorf("amqp dial: %w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("amqp channel: %w", err)
	}
	b := &Bus{conn: conn, ch: ch, exchange: os.Getenv("RABBITMQ_EXCHANGE")}
	if err := ch.ExchangeDeclare(b.exchange, "topic", true, false, false, false, nil); err != nil {
		conn.Close()
		return nil, fmt.Errorf("exchange declare: %w", err)
	}
	return b, nil
}

// Alive — соединение с брокером открыто (для /ready).
func (b *Bus) Alive() bool { return !b.conn.IsClosed() }

// Serve объявляет очередь, привязывает её к типам событий из routes и начинает
// обработку. Ошибка в возвращённом канале значит, что доставка прекратилась.
func (b *Bus) Serve(ctx context.Context, queue string, routes map[string]Handler) (<-chan error, error) {
	q, err := b.ch.QueueDeclare(queue, true, false, false, false, nil)
	if err != nil {
		return nil, fmt.Errorf("queue declare %s: %w", queue, err)
	}
	for key := range routes {
		if err := b.ch.QueueBind(q.Name, key, b.exchange, false, nil); err != nil {
			return nil, fmt.Errorf("bind %s: %w", key, err)
		}
	}
	// не больше 10 неподтверждённых сообщений за раз
	if err := b.ch.Qos(10, 0, false); err != nil {
		return nil, fmt.Errorf("qos: %w", err)
	}
	deliveries, err := b.ch.Consume(q.Name, "", false, false, false, false, nil)
	if err != nil {
		return nil, fmt.Errorf("consume %s: %w", queue, err)
	}

	done := make(chan error, 1)
	go func() {
		for d := range deliveries {
			handle(ctx, d, routes)
		}
		done <- errors.New("rabbitmq delivery channel closed")
	}()
	return done, nil
}

// acker — то, что нужно от amqp.Delivery; отдельный интерфейс упрощает тесты.
type acker interface {
	Ack(multiple bool) error
	Nack(multiple, requeue bool) error
}

// retryDelay — пауза перед возвратом сообщения в очередь, чтобы при упавшей БД
// не крутить одно и то же сообщение без остановки.
var retryDelay = 2 * time.Second

func handle(ctx context.Context, d amqp.Delivery, routes map[string]Handler) {
	process(ctx, d.Body, d.Redelivered, d, routes)
}

func process(ctx context.Context, body []byte, redelivered bool, d acker, routes map[string]Handler) {
	var ev Event
	if err := json.Unmarshal(body, &ev); err != nil {
		slog.Warn("drop malformed event", "error", err)
		d.Nack(false, false)
		return
	}
	h, ok := routes[ev.Type]
	if !ok {
		d.Ack(false) // не наше событие — просто подтверждаем
		return
	}
	err := h(ctx, ev)
	switch {
	case err == nil:
		d.Ack(false)
	case errors.Is(err, ErrPermanent):
		slog.Warn("drop event", "type", ev.Type, "trace_id", ev.TraceID, "error", err)
		d.Nack(false, false)
	default:
		slog.Warn("event failed, will retry", "type", ev.Type, "trace_id", ev.TraceID, "redelivered", redelivered, "error", err)
		select {
		case <-time.After(retryDelay):
		case <-ctx.Done():
		}
		d.Nack(false, true)
	}
}

func (b *Bus) Close() {
	b.ch.Close()
	b.conn.Close()
}
