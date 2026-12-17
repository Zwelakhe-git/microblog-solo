package reqctx

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestHolderRoundTrip(t *testing.T) {
	ctx, h := New(context.Background())
	h.TraceId = "trace-1"

	id := uuid.New()
	SetUserId(ctx, &id)
	SetToken(ctx, "tok")
	SetError(ctx, errors.New("boom"))

	if TraceId(ctx) != "trace-1" {
		t.Errorf("TraceId = %q", TraceId(ctx))
	}
	if got := UserId(ctx); got == nil || *got != id {
		t.Errorf("UserId = %v, ожидали %v", got, id)
	}
	if got := Token(ctx); got == nil || *got != "tok" {
		t.Errorf("Token = %v", got)
	}
	if h.Err == nil || h.Err.Error() != "boom" {
		t.Errorf("Err = %v", h.Err)
	}
}

func TestSetError_NilDoesNotOverwrite(t *testing.T) {
	ctx, h := New(context.Background())
	SetError(ctx, errors.New("first"))
	SetError(ctx, nil)
	if h.Err == nil {
		t.Fatal("SetError(nil) стёр сохранённую ошибку")
	}
}

func TestWithoutHolder_IsSafe(t *testing.T) {
	ctx := context.Background()
	id := uuid.New()

	// не должно паниковать
	SetUserId(ctx, &id)
	SetToken(ctx, "tok")
	SetError(ctx, errors.New("x"))

	if TraceId(ctx) != "" || UserId(ctx) != nil || Token(ctx) != nil {
		t.Fatal("без Holder геттеры должны возвращать нулевые значения")
	}
}
