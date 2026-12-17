CREATE TABLE comments (
    id         UUID          PRIMARY KEY DEFAULT gen_random_uuid(),
    post_id    UUID          NOT NULL REFERENCES posts(id)    ON DELETE CASCADE,
    author_id  UUID          NOT NULL REFERENCES users(id)    ON DELETE CASCADE,
    parent_id  UUID          REFERENCES comments(id)          ON DELETE CASCADE,
    text       VARCHAR(500)  NOT NULL,
    status     content_status NOT NULL DEFAULT 'active',
    created_at TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ,

    CONSTRAINT comments_no_self_parent CHECK (parent_id IS NULL OR parent_id <> id),
    CONSTRAINT comments_status_allowed CHECK (status IN ('active', 'deleted'))
);

CREATE INDEX comments_post_created_idx   ON comments (post_id, created_at, id)   WHERE status = 'active';
CREATE INDEX comments_parent_created_idx ON comments (parent_id, created_at, id) WHERE parent_id IS NOT NULL;
CREATE INDEX comments_author_created_idx ON comments (author_id, created_at DESC);

CREATE TRIGGER comments_set_updated_at
    BEFORE UPDATE ON comments
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE OR REPLACE FUNCTION comments_normalize_parent() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    p comments%ROWTYPE;
BEGIN
    IF NEW.parent_id IS NULL THEN
        RETURN NEW;
    END IF;

    SELECT * INTO p FROM comments WHERE id = NEW.parent_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'parent comment % does not exist', NEW.parent_id
            USING ERRCODE = 'foreign_key_violation';
    END IF;

    IF p.post_id <> NEW.post_id THEN
        RAISE EXCEPTION 'parent comment % belongs to another post', NEW.parent_id
            USING ERRCODE = 'check_violation';
    END IF;

    IF p.parent_id IS NOT NULL THEN
        NEW.parent_id := p.parent_id;
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER comments_normalize_parent
    BEFORE INSERT OR UPDATE OF parent_id, post_id ON comments
    FOR EACH ROW EXECUTE FUNCTION comments_normalize_parent();

COMMENT ON TABLE comments IS 'Soft delete (status=deleted) сохраняет структуру ветки.';

CREATE TABLE post_likes (
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    post_id    UUID        NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, post_id)
);
CREATE INDEX post_likes_post_idx ON post_likes (post_id);

CREATE TABLE comment_likes (
    user_id    UUID        NOT NULL REFERENCES users(id)      ON DELETE CASCADE,
    comment_id UUID        NOT NULL REFERENCES comments(id)   ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, comment_id)
);
CREATE INDEX comment_likes_comment_idx ON comment_likes (comment_id);

CREATE TABLE subscriptions (
    follower_id  UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    following_id UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (follower_id, following_id),
    CONSTRAINT subscriptions_no_self CHECK (follower_id <> following_id)
);
CREATE INDEX subscriptions_following_idx ON subscriptions (following_id);

CREATE TABLE favorites (
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    post_id    UUID        NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, post_id)
);
CREATE INDEX favorites_post_idx ON favorites (post_id);
