CREATE TABLE posts (
    id               UUID           PRIMARY KEY DEFAULT gen_random_uuid(),
    author_id        UUID           NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    text             VARCHAR(2000),
    original_post_id UUID           REFERENCES posts(id) ON DELETE SET NULL,
    status           content_status NOT NULL DEFAULT 'active',
    created_at       TIMESTAMPTZ    NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ,

    CONSTRAINT posts_no_self_repost CHECK (original_post_id IS NULL OR original_post_id <> id)
);

CREATE INDEX posts_author_created_idx ON posts (author_id, created_at DESC, id DESC);
CREATE INDEX posts_created_idx        ON posts (created_at DESC, id DESC) WHERE status = 'active';
CREATE INDEX posts_original_idx       ON posts (original_post_id) WHERE original_post_id IS NOT NULL;

CREATE TRIGGER posts_set_updated_at
    BEFORE UPDATE ON posts
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

COMMENT ON TABLE posts IS
    'Soft delete: status=deleted + очистка text приложением. Каскады FK срабатывают только на физический DELETE.';
COMMENT ON CONSTRAINT posts_no_self_repost ON posts IS
    'Инвариант "пост без текста обязан иметь медиа" проверяется в Go-слое: CHECK не видит post_media.';

CREATE TABLE post_media (
    id         UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    post_id    UUID         NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    file_url   VARCHAR(255) NOT NULL,
    file_type  VARCHAR(50)  NOT NULL,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT post_media_type_allowed CHECK (file_type IN ('image', 'video', 'gif'))
);

CREATE INDEX post_media_post_idx ON post_media (post_id);

CREATE OR REPLACE FUNCTION post_media_enforce_limit() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    cnt integer;
BEGIN
    SELECT count(*) INTO cnt FROM post_media WHERE post_id = NEW.post_id;
    IF cnt > 4 THEN
        RAISE EXCEPTION 'post % has % media files, limit is 4', NEW.post_id, cnt
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END;
$$;

CREATE CONSTRAINT TRIGGER post_media_limit
    AFTER INSERT OR UPDATE OF post_id ON post_media
    DEFERRABLE INITIALLY IMMEDIATE
    FOR EACH ROW EXECUTE FUNCTION post_media_enforce_limit();
