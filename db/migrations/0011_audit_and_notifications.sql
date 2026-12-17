CREATE TABLE public.audit_log (
    id BIGSERIAL PRIMARY KEY,
    table_name TEXT NOT NULL,
    record_id UUID NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('INSERT', 'UPDATE', 'DELETE')),
    old_values JSONB,
    new_values JSONB,
    changed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    changed_by UUID
);

CREATE INDEX audit_log_table_record_idx ON public.audit_log (table_name, record_id);
CREATE INDEX audit_log_changed_at_idx ON public.audit_log (changed_at);

CREATE OR REPLACE FUNCTION public.audit_status_change() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    INSERT INTO public.audit_log (table_name, record_id, action, old_values, new_values, changed_by)
    VALUES (
        TG_TABLE_NAME,
        CASE WHEN TG_OP = 'DELETE' THEN OLD.id ELSE NEW.id END,
        TG_OP,
        CASE WHEN TG_OP IN ('UPDATE', 'DELETE') THEN to_jsonb(OLD) - 'password_hash' ELSE NULL END,
        CASE WHEN TG_OP IN ('INSERT', 'UPDATE') THEN to_jsonb(NEW) - 'password_hash' ELSE NULL END,
        NULL  
    );
    RETURN NULL;  
END;
$$;

CREATE TRIGGER audit_users_status
    AFTER UPDATE OF status ON auth.users
    FOR EACH ROW EXECUTE FUNCTION public.audit_status_change();

CREATE TRIGGER audit_posts_status
    AFTER UPDATE OF status ON post.posts
    FOR EACH ROW EXECUTE FUNCTION public.audit_status_change();

CREATE TRIGGER audit_reports_status
    AFTER UPDATE OF status ON moderation.reports
    FOR EACH ROW EXECUTE FUNCTION public.audit_status_change();

CREATE OR REPLACE FUNCTION public.create_reply_notification() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp, public AS $$
DECLARE
    parent_author uuid;
BEGIN
    IF NEW.parent_id IS NULL THEN
        RETURN NULL;
    END IF;

    SELECT author_id INTO parent_author
    FROM comment.comments
    WHERE id = NEW.parent_id;

    IF parent_author IS NULL OR parent_author = NEW.author_id THEN
        RETURN NULL;
    END IF;

    INSERT INTO notification.notifications (user_id, type, text)
    VALUES (
        parent_author,
        'new_reply',
        format('Новый ответ (comment %s) на ваш комментарий (comment %s, post %s)', NEW.id, NEW.parent_id, NEW.post_id)
    );

    RETURN NULL;
END;
$$;

CREATE TRIGGER notify_on_reply
    AFTER INSERT ON comment.comments
    FOR EACH ROW EXECUTE FUNCTION public.create_reply_notification();
