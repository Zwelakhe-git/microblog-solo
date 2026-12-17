CREATE TABLE reports (
    id          UUID          PRIMARY KEY DEFAULT gen_random_uuid(),
    reporter_id UUID          NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    target_type content_type  NOT NULL,
    target_id   UUID          NOT NULL,
    reason      ban_reason    NOT NULL,
    status      report_status NOT NULL DEFAULT 'waiting for desicion',
    created_at  TIMESTAMPTZ   NOT NULL DEFAULT now()
);

CREATE INDEX reports_queue_idx    ON reports (created_at, id) WHERE status = 'waiting for desicion';
CREATE INDEX reports_target_idx   ON reports (target_type, target_id);
CREATE INDEX reports_reporter_idx ON reports (reporter_id, created_at DESC);

CREATE OR REPLACE FUNCTION reports_validate_target() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    ok boolean;
BEGIN
    CASE NEW.target_type
        WHEN 'post'    THEN SELECT EXISTS(SELECT 1 FROM posts    WHERE id = NEW.target_id) INTO ok;
        WHEN 'comment' THEN SELECT EXISTS(SELECT 1 FROM comments WHERE id = NEW.target_id) INTO ok;
        WHEN 'account' THEN SELECT EXISTS(SELECT 1 FROM users    WHERE id = NEW.target_id) INTO ok;
    END CASE;

    IF NOT ok THEN
        RAISE EXCEPTION 'report target % of type % does not exist', NEW.target_id, NEW.target_type
            USING ERRCODE = 'foreign_key_violation';
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER reports_validate_target
    BEFORE INSERT OR UPDATE OF target_type, target_id ON reports
    FOR EACH ROW EXECUTE FUNCTION reports_validate_target();

COMMENT ON COLUMN reports.target_type IS
    'API значение "user" маппится в DB "account" на уровне Go DTO (ENUM content_type по HLD).';
COMMENT ON TABLE reports IS
    'Жалобы сохраняются при удалении контента (аудит модерации): FK на target_id отсутствует, проверка на INSERT/UPDATE.';

CREATE TABLE notifications (
    id         UUID              PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID              NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type       notification_type NOT NULL,
    text       VARCHAR(500)      NOT NULL,
    is_read    BOOLEAN           NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ       NOT NULL DEFAULT now()
);

CREATE INDEX notifications_user_idx   ON notifications (user_id, created_at DESC);
CREATE INDEX notifications_unread_idx ON notifications (user_id) WHERE NOT is_read;

COMMENT ON COLUMN notifications.type IS
    'notification_type, а не content_type: исправление дефекта HLD (значения report_result/ban_notice/new_reply).';
