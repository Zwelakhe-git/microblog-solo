// Package reqctx хранит данные запроса (trace_id, пользователь, ошибка)
// в одном Holder, который Logger кладёт в контекст.
package reqctx

import (
	"context"

	"github.com/google/uuid"
)

type Holder struct {
	TraceID string
	UserID  *uuid.UUID
	Err     error
}

type key struct{}

func New(ctx context.Context) (context.Context, *Holder) {
	h := &Holder{}
	return context.WithValue(ctx, key{}, h), h
}

func get(ctx context.Context) *Holder {
	h, _ := ctx.Value(key{}).(*Holder)
	return h
}

func TraceID(ctx context.Context) string {
	if h := get(ctx); h != nil {
		return h.TraceID
	}
	return ""
}

func UserID(ctx context.Context) *uuid.UUID {
	if h := get(ctx); h != nil {
		return h.UserID
	}
	return nil
}

func SetUserID(ctx context.Context, id uuid.UUID) {
	if h := get(ctx); h != nil {
		h.UserID = &id
	}
}

func SetError(ctx context.Context, err error) {
	if h := get(ctx); h != nil && err != nil {
		h.Err = err
	}
}
