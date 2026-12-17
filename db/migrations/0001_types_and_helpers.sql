CREATE TYPE content_status AS ENUM ('active', 'deleted', 'banned', 'hidden');
CREATE TYPE user_role      AS ENUM ('user', 'admin');
CREATE TYPE content_type   AS ENUM ('post', 'account', 'comment');

CREATE TYPE ban_reason AS ENUM (
    'spam',
    'cruel content',
    'NSFW content',
    'Political hate speech',
    'fake person',
    'bullying'
);

CREATE TYPE report_status AS ENUM (
    'waiting for desicion',
    'unbanned',
    'banned',
    'Dismissed'
);

CREATE TYPE notification_type AS ENUM ('report_result', 'ban_notice', 'new_reply');

COMMENT ON TYPE notification_type IS
    'HLD fix: notifications.type не может использовать content_type (post/account/comment).';

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW IS DISTINCT FROM OLD THEN
        NEW.updated_at := now();
    END IF;
    RETURN NEW;
END;
$$;
