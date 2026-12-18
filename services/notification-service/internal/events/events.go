// Package events превращает события RabbitMQ в уведомления.
//
// Слушаем (очередь notification.q):
//   - report.resolved — модератор решил жалобу → report_result автору жалобы;
//   - content.banned  — модератор заблокировал пост/комментарий → ban_notice автору;
//   - user.banned     — заблокирован аккаунт → ban_notice владельцу.
//
// comment.created НЕ слушаем: уведомление new_reply создаёт триггер БД
// notify_on_reply (миграция 0011), иначе получились бы дубли.
package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"notification_service/internal/mq"
	"notification_service/internal/notification"

	"github.com/google/uuid"
)

// Store — то, что нужно от БД (реализация: store.Store).
type Store interface {
	// CreateIfAbsent создаёт уведомление, если уведомления с таким DedupKey ещё нет.
	CreateIfAbsent(ctx context.Context, n notification.Notification) (bool, error)
}

// Payload событий — контракт с издателями (moderation-service, auth-service).
type ReportResolved struct {
	ReportID   uuid.UUID `json:"report_id"`
	ReporterID uuid.UUID `json:"reporter_id"`
	TargetType string    `json:"target_type"` // post | comment | account (или user)
	Status     string    `json:"status"`      // banned | unbanned | Dismissed (report_status)
	Reason     string    `json:"reason"`      // ban_reason из жалобы
}

type ContentBanned struct {
	TargetType string    `json:"target_type"` // post | comment
	TargetID   uuid.UUID `json:"target_id"`
	AuthorID   uuid.UUID `json:"author_id"`
	Reason     string    `json:"reason"`
}

type UserBanned struct {
	UserID uuid.UUID `json:"user_id"`
	Reason string    `json:"reason"`
}

type Processor struct {
	Store Store
}

// Routes — тип события → обработчик (для mq.Bus.Serve).
func (p *Processor) Routes() map[string]mq.Handler {
	return map[string]mq.Handler{
		"report.resolved": p.reportResolved,
		"content.banned":  p.contentBanned,
		"user.banned":     p.userBanned,
	}
}

func decode(ev mq.Event, v any) error {
	if err := json.Unmarshal(ev.Payload, v); err != nil {
		return fmt.Errorf("%s: bad payload: %v: %w", ev.Type, err, mq.ErrPermanent)
	}
	return nil
}

func permanent(ev mq.Event, msg string) error {
	return fmt.Errorf("%s: %s: %w", ev.Type, msg, mq.ErrPermanent)
}

// eventKey различает повторную доставку того же события (одинаковое время)
// и новое событие о том же объекте (бан → разбан → снова бан).
func eventKey(ev mq.Event) string {
	if ev.CreatedAt.IsZero() {
		return ""
	}
	return ":" + ev.CreatedAt.UTC().Format("20060102T150405.000000000")
}

func (p *Processor) save(ctx context.Context, ev mq.Event, n notification.Notification) error {
	n.Text = notification.Truncate(n.Text)
	_, err := p.Store.CreateIfAbsent(ctx, n)
	if errors.Is(err, notification.ErrRecipientNotFound) {
		return permanent(ev, "recipient does not exist")
	}
	return err // остальные ошибки временные: сообщение вернётся в очередь
}

func (p *Processor) reportResolved(ctx context.Context, ev mq.Event) error {
	var pl ReportResolved
	if err := decode(ev, &pl); err != nil {
		return err
	}
	if pl.ReportID == uuid.Nil || pl.ReporterID == uuid.Nil {
		return permanent(ev, "report_id and reporter_id are required")
	}
	text, ok := ReportResultText(pl)
	if !ok {
		return permanent(ev, "unknown report status "+pl.Status)
	}
	return p.save(ctx, ev, notification.Notification{
		UserID:   pl.ReporterID,
		Type:     notification.TypeReportResult,
		Text:     text,
		DedupKey: "report.resolved:" + pl.ReportID.String(), // у жалобы одно решение
	})
}

func (p *Processor) contentBanned(ctx context.Context, ev mq.Event) error {
	var pl ContentBanned
	if err := decode(ev, &pl); err != nil {
		return err
	}
	if pl.TargetID == uuid.Nil || pl.AuthorID == uuid.Nil {
		return permanent(ev, "target_id and author_id are required")
	}
	if pl.TargetType != "post" && pl.TargetType != "comment" {
		return permanent(ev, "target_type must be post or comment")
	}
	return p.save(ctx, ev, notification.Notification{
		UserID: pl.AuthorID,
		Type:   notification.TypeBanNotice,
		Text: fmt.Sprintf("Ваш %s заблокирован модератором. Причина: %s. (%s %s)",
			targetName(pl.TargetType), reasonName(pl.Reason), pl.TargetType, pl.TargetID),
		DedupKey: "content.banned:" + pl.TargetType + ":" + pl.TargetID.String() + eventKey(ev),
	})
}

func (p *Processor) userBanned(ctx context.Context, ev mq.Event) error {
	var pl UserBanned
	if err := decode(ev, &pl); err != nil {
		return err
	}
	if pl.UserID == uuid.Nil {
		return permanent(ev, "user_id is required")
	}
	return p.save(ctx, ev, notification.Notification{
		UserID:   pl.UserID,
		Type:     notification.TypeBanNotice,
		Text:     fmt.Sprintf("Ваш аккаунт заблокирован. Причина: %s.", reasonName(pl.Reason)),
		DedupKey: "user.banned:" + pl.UserID.String() + eventKey(ev),
	})
}

// ReportResultText — текст для автора жалобы; false, если статус не итоговый.
func ReportResultText(pl ReportResolved) (string, bool) {
	what := targetName(pl.TargetType)
	switch strings.ToLower(pl.Status) {
	case "banned":
		return fmt.Sprintf("Ваша жалоба на %s рассмотрена: нарушение подтверждено, %s заблокирован. Причина: %s.",
			what, what, reasonName(pl.Reason)), true
	case "unbanned", "dismissed":
		return fmt.Sprintf("Ваша жалоба на %s рассмотрена: нарушений не найдено.", what), true
	default: // "waiting for desicion" и неизвестное — решения ещё нет
		return "", false
	}
}

func targetName(t string) string {
	switch t {
	case "post":
		return "пост"
	case "comment":
		return "комментарий"
	case "account", "user":
		return "аккаунт"
	default:
		return "контент"
	}
}

// reasons — значения ENUM ban_reason и их текст для пользователя.
var reasons = map[string]string{
	"spam":                  "спам",
	"cruel content":         "жестокий контент",
	"NSFW content":          "контент 18+",
	"Political hate speech": "политическая ненависть",
	"fake person":           "фейковый аккаунт",
	"bullying":              "травля",
}

func reasonName(r string) string {
	if v, ok := reasons[r]; ok {
		return v
	}
	if r == "" {
		return "нарушение правил"
	}
	return r
}
