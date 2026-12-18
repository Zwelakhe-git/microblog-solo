package events

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"notification_service/internal/mq"
	"notification_service/internal/notification"

	"github.com/google/uuid"
)

// fakeStore запоминает уведомления и, как настоящая БД, игнорирует повтор DedupKey.
type fakeStore struct {
	saved []notification.Notification
	keys  map[string]bool
	err   error
}

func (s *fakeStore) CreateIfAbsent(_ context.Context, n notification.Notification) (bool, error) {
	if s.err != nil {
		return false, s.err
	}
	if s.keys == nil {
		s.keys = map[string]bool{}
	}
	if s.keys[n.DedupKey] {
		return false, nil
	}
	s.keys[n.DedupKey] = true
	s.saved = append(s.saved, n)
	return true, nil
}

var at = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

func event(t *testing.T, typ string, payload any) mq.Event {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return mq.Event{Type: typ, Payload: raw, CreatedAt: at}
}

func run(t *testing.T, s *fakeStore, ev mq.Event) error {
	t.Helper()
	h, ok := (&Processor{Store: s}).Routes()[ev.Type]
	if !ok {
		t.Fatalf("нет обработчика для %s", ev.Type)
	}
	return h(context.Background(), ev)
}

func TestReportResolved(t *testing.T) {
	reporter := uuid.New()
	cases := []struct {
		status, want string
	}{
		{"banned", "нарушение подтверждено, пост заблокирован. Причина: спам"},
		{"Dismissed", "нарушений не найдено"},
		{"unbanned", "нарушений не найдено"},
	}
	for _, c := range cases {
		t.Run(c.status, func(t *testing.T) {
			s := &fakeStore{}
			err := run(t, s, event(t, "report.resolved", ReportResolved{
				ReportID: uuid.New(), ReporterID: reporter, TargetType: "post", Status: c.status, Reason: "spam",
			}))
			if err != nil {
				t.Fatal(err)
			}
			n := s.saved[0]
			if n.UserID != reporter || n.Type != notification.TypeReportResult || !strings.Contains(n.Text, c.want) {
				t.Fatalf("уведомление = %+v", n)
			}
		})
	}
}

func TestReportResolved_RedeliveryCreatesOne(t *testing.T) {
	s := &fakeStore{}
	ev := event(t, "report.resolved", ReportResolved{ReportID: uuid.New(), ReporterID: uuid.New(), TargetType: "comment", Status: "banned"})
	for i := 0; i < 3; i++ {
		if err := run(t, s, ev); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.saved) != 1 {
		t.Fatalf("уведомлений %d, ожидали 1", len(s.saved))
	}
}

func TestContentBanned(t *testing.T) {
	s := &fakeStore{}
	author, post := uuid.New(), uuid.New()
	err := run(t, s, event(t, "content.banned", ContentBanned{TargetType: "post", TargetID: post, AuthorID: author, Reason: "NSFW content"}))
	if err != nil {
		t.Fatal(err)
	}
	n := s.saved[0]
	if n.UserID != author || n.Type != notification.TypeBanNotice ||
		!strings.Contains(n.Text, "Ваш пост заблокирован модератором. Причина: контент 18+") ||
		!strings.Contains(n.Text, post.String()) {
		t.Fatalf("уведомление = %+v", n)
	}
}

func TestUserBanned_NewBanIsNewNotification(t *testing.T) {
	s := &fakeStore{}
	user := uuid.New()
	first := event(t, "user.banned", UserBanned{UserID: user, Reason: "bullying"})
	second := first
	second.CreatedAt = at.Add(time.Hour) // забанили снова после разбана

	for _, ev := range []mq.Event{first, first, second} {
		if err := run(t, s, ev); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.saved) != 2 {
		t.Fatalf("уведомлений %d, ожидали 2 (повтор доставки не считается)", len(s.saved))
	}
	if !strings.Contains(s.saved[0].Text, "Ваш аккаунт заблокирован. Причина: травля") {
		t.Errorf("текст = %q", s.saved[0].Text)
	}
}

func TestBadEventsArePermanent(t *testing.T) {
	cases := map[string]mq.Event{
		"не JSON":              {Type: "user.banned", Payload: json.RawMessage(`"x"`)},
		"нет user_id":          event(t, "user.banned", map[string]string{"reason": "spam"}),
		"нет reporter_id":      event(t, "report.resolved", map[string]any{"report_id": uuid.New(), "status": "banned"}),
		"жалоба ещё не решена": event(t, "report.resolved", ReportResolved{ReportID: uuid.New(), ReporterID: uuid.New(), Status: "waiting for desicion"}),
		"блокировка аккаунта как content": event(t, "content.banned", ContentBanned{TargetType: "account", TargetID: uuid.New(), AuthorID: uuid.New()}),
	}
	for name, ev := range cases {
		t.Run(name, func(t *testing.T) {
			s := &fakeStore{}
			if err := run(t, s, ev); !errors.Is(err, mq.ErrPermanent) {
				t.Fatalf("ожидали ErrPermanent, получили %v", err)
			}
			if len(s.saved) != 0 {
				t.Error("из кривого события создано уведомление")
			}
		})
	}
}

func TestStoreErrors(t *testing.T) {
	ev := event(t, "user.banned", UserBanned{UserID: uuid.New()})

	err := run(t, &fakeStore{err: errors.New("db down")}, ev)
	if err == nil || errors.Is(err, mq.ErrPermanent) {
		t.Errorf("БД недоступна — ошибка должна быть временной (повтор), получили %v", err)
	}
	err = run(t, &fakeStore{err: notification.ErrRecipientNotFound}, ev)
	if !errors.Is(err, mq.ErrPermanent) {
		t.Errorf("получателя нет — повтор не поможет, получили %v", err)
	}
}

func TestUnknownReasonShownAsIs(t *testing.T) {
	if got := reasonName("something new"); got != "something new" {
		t.Errorf("reasonName = %q", got)
	}
	if got := reasonName(""); got != "нарушение правил" {
		t.Errorf("reasonName(\"\") = %q", got)
	}
}
