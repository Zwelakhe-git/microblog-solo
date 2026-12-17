CREATE SCHEMA auth;
CREATE SCHEMA profile;
CREATE SCHEMA post;
CREATE SCHEMA comment;
CREATE SCHEMA media;
CREATE SCHEMA moderation;
CREATE SCHEMA notification;

ALTER TABLE public.users SET SCHEMA auth;
ALTER TABLE public.posts SET SCHEMA post;
ALTER TABLE public.post_likes SET SCHEMA post;
ALTER TABLE public.favorites SET SCHEMA post;
ALTER TABLE public.comments SET SCHEMA comment;
ALTER TABLE public.comment_likes SET SCHEMA comment;
ALTER TABLE public.subscriptions SET SCHEMA profile;
ALTER TABLE public.post_media SET SCHEMA media;
ALTER TABLE public.reports SET SCHEMA moderation;
ALTER TABLE public.notifications SET SCHEMA notification;

CREATE TABLE profile.profiles (
    id UUID PRIMARY KEY REFERENCES auth.users(id) ON DELETE CASCADE,
    username VARCHAR(30) NOT NULL,
    avatar_url VARCHAR(255),
    bio VARCHAR(500),
    location VARCHAR(200),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ,
    CONSTRAINT users_username_format CHECK (username ~ '^[A-Za-z0-9_]{3,30}$')
);

INSERT INTO profile.profiles (id, username, avatar_url, bio, location, created_at, updated_at)
SELECT id, username, avatar_url, bio, location, created_at, updated_at
FROM auth.users;

CREATE UNIQUE INDEX users_username_lower_uidx ON profile.profiles (lower(username));
CREATE TRIGGER profiles_set_updated_at
    BEFORE UPDATE ON profile.profiles
    FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();

ALTER TABLE auth.users
    DROP COLUMN username,
    DROP COLUMN avatar_url,
    DROP COLUMN bio,
    DROP COLUMN location;

-- Preserve atomic registration until the profile creation workflow uses events.
CREATE FUNCTION auth.register_user(
    account_id UUID, account_login TEXT, account_password_hash TEXT,
    profile_username TEXT, profile_avatar_url TEXT, profile_bio TEXT, profile_location TEXT
)
RETURNS TABLE (role public.user_role, status public.content_status, created_at TIMESTAMPTZ)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    RETURN QUERY
        INSERT INTO auth.users AS u (id, login, password_hash)
        VALUES (account_id, account_login, account_password_hash)
        RETURNING u.role, u.status, u.created_at;

    INSERT INTO profile.profiles (id, username, avatar_url, bio, location, created_at)
    SELECT u.id, profile_username, profile_avatar_url, profile_bio, profile_location, u.created_at
    FROM auth.users AS u WHERE u.id = account_id;
END;
$$;

REVOKE ALL ON FUNCTION auth.register_user(UUID, TEXT, TEXT, TEXT, TEXT, TEXT, TEXT) FROM PUBLIC;

CREATE OR REPLACE FUNCTION public.post_media_enforce_limit() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    cnt integer;
BEGIN
    SELECT count(*) INTO cnt FROM media.post_media WHERE post_id = NEW.post_id;
    IF cnt > 4 THEN
        RAISE EXCEPTION 'post % has % media files, limit is 4', NEW.post_id, cnt
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END;
$$;

CREATE OR REPLACE FUNCTION public.comments_normalize_parent() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    p comment.comments%ROWTYPE;
BEGIN
    IF NEW.parent_id IS NULL THEN
        RETURN NEW;
    END IF;

    SELECT * INTO p FROM comment.comments WHERE id = NEW.parent_id;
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

CREATE OR REPLACE FUNCTION public.reports_validate_target() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    ok boolean;
BEGIN
    CASE NEW.target_type
        WHEN 'post' THEN SELECT EXISTS(SELECT 1 FROM post.posts WHERE id = NEW.target_id) INTO ok;
        WHEN 'comment' THEN SELECT EXISTS(SELECT 1 FROM comment.comments WHERE id = NEW.target_id) INTO ok;
        WHEN 'account' THEN SELECT EXISTS(SELECT 1 FROM auth.users WHERE id = NEW.target_id) INTO ok;
    END CASE;

    IF NOT ok THEN
        RAISE EXCEPTION 'report target % of type % does not exist', NEW.target_id, NEW.target_type
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    RETURN NEW;
END;
$$;
