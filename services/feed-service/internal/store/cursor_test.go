package store

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCursorRoundTrip(t *testing.T) {
	want := Cursor{
		CreatedAt: time.Date(2026, 12, 12, 9, 30, 0, 123456789, time.UTC),
		ID:        uuid.MustParse("550e8400-e29b-41d4-a716-446655440000"),
	}

	got, err := DecodeCursor(EncodeCursor(want))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) || got.ID != want.ID {
		t.Fatalf("got %v %v, want %v %v", got.CreatedAt, got.ID, want.CreatedAt, want.ID)
	}
}

func TestDecodeCursorRejectsGarbage(t *testing.T) {
	for _, raw := range []string{"", "!!!", "bm90LWEtY3Vyc29y"} {
		if _, err := DecodeCursor(raw); err == nil {
			t.Fatalf("expected error for %q", raw)
		}
	}
}
