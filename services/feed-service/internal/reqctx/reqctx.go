package reqctx

import (
	"context"

	"github.com/google/uuid"
)

type Holder struct {
	UserID  *uuid.UUID
	Err     error
	TraceId string
	Token   *string
}

type requestInfoKey struct{}

func SetError(ctx context.Context, err error) {
	if err == nil {
		return
	}
	if h, ok := ctx.Value(requestInfoKey{}).(*Holder); ok {
		h.Err = err
	}
}

func SetUserId(ctx context.Context, userId *uuid.UUID) {
	if h, ok := ctx.Value(requestInfoKey{}).(*Holder); ok {
		h.UserID = userId
	}
}

func TraceId(ctx context.Context) string {
	if h, ok := ctx.Value(requestInfoKey{}).(*Holder); ok {
		return h.TraceId
	}
	return ""
}

func UserId(ctx context.Context) *uuid.UUID {
	if h, ok := ctx.Value(requestInfoKey{}).(*Holder); ok {
		return h.UserID
	}
	return nil
}

func New(ctx context.Context) (context.Context, *Holder) {
	h := &Holder{}
	ctx = context.WithValue(ctx, requestInfoKey{}, h)
	return ctx, h
}

func Token(ctx context.Context) *string {
	if h, ok := ctx.Value(requestInfoKey{}).(*Holder); ok {
		return h.Token
	}
	return nil
}

func SetToken(ctx context.Context, token string) {
	if h, ok := ctx.Value(requestInfoKey{}).(*Holder); ok {
		h.Token = &token
	}
}
