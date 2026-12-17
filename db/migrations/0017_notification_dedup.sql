-- Идемпотентность notification-service: RabbitMQ доставляет событие «хотя бы один раз»,
-- повторная доставка не должна создавать второе уведомление.
-- dedup_key = тип события + id объекта (+ время события), см. internal/events.
-- Уведомления от триггера notify_on_reply (new_reply) ключа не имеют — NULL.
ALTER TABLE notification.notifications ADD COLUMN dedup_key VARCHAR(200);

CREATE UNIQUE INDEX notifications_dedup_key_uniq
    ON notification.notifications (dedup_key)
    WHERE dedup_key IS NOT NULL;
