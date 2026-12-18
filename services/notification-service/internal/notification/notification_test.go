package notification

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

func TestCursorRoundTrip(t *testing.T) {
	c := Cursor{CreatedAt: time.Date(2026, 12, 16, 12, 0, 0, 123456789, time.UTC), ID: uuid.New()}
	got, err := DecodeCursor(c.Encode())
	if err != nil || !got.CreatedAt.Equal(c.CreatedAt) || got.ID != c.ID {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, bad := range []string{"", "%%%", "bm8tc2VwYXJhdG9y", "YWJjfGRlZg"} {
		if _, err := DecodeCursor(bad); err == nil {
			t.Errorf("DecodeCursor(%q) без ошибки", bad)
		}
	}
}

func TestTruncateCountsRunes(t *testing.T) {
	long := strings.Repeat("ж", MaxTextLen+10)
	got := Truncate(long)
	if utf8.RuneCountInString(got) != MaxTextLen {
		t.Fatalf("длина %d символов", utf8.RuneCountInString(got))
	}
	if Truncate("коротко") != "коротко" {
		t.Error("короткий текст изменился")
	}
}
