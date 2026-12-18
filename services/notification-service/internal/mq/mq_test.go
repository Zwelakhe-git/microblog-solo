package mq

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

type fakeDelivery struct {
	acked, nacked, requeued bool
}

func (f *fakeDelivery) Ack(bool) error { f.acked = true; return nil }
func (f *fakeDelivery) Nack(_, requeue bool) error {
	f.nacked, f.requeued = true, requeue
	return nil
}

func TestProcess(t *testing.T) {
	retryDelay = time.Millisecond
	ok := func(context.Context, Event) error { return nil }
	permanent := func(context.Context, Event) error { return fmt.Errorf("bad payload: %w", ErrPermanent) }
	transient := func(context.Context, Event) error { return errors.New("db down") }
	routes := map[string]Handler{"a.ok": ok, "a.perm": permanent, "a.temp": transient}

	cases := []struct {
		name                    string
		body                    string
		acked, nacked, requeued bool
	}{
		{"обработано", `{"type":"a.ok"}`, true, false, false},
		{"чужой тип — подтверждаем", `{"type":"other"}`, true, false, false},
		{"не JSON — выбрасываем", `garbage`, false, true, false},
		{"кривое событие — выбрасываем", `{"type":"a.perm"}`, false, true, false},
		{"временная ошибка — назад в очередь", `{"type":"a.temp"}`, false, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := &fakeDelivery{}
			process(context.Background(), []byte(c.body), false, d, routes)
			if d.acked != c.acked || d.nacked != c.nacked || d.requeued != c.requeued {
				t.Fatalf("ack=%v nack=%v requeue=%v", d.acked, d.nacked, d.requeued)
			}
		})
	}
}
