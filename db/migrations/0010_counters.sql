ALTER TABLE post.posts
    ADD COLUMN IF NOT EXISTS likes_count    integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS comments_count integer NOT NULL DEFAULT 0;

ALTER TABLE auth.users
    ADD COLUMN IF NOT EXISTS followers_count integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS posts_count     integer NOT NULL DEFAULT 0;

ALTER TABLE post.posts
    ADD CONSTRAINT posts_likes_count_nonneg    CHECK (likes_count >= 0),
    ADD CONSTRAINT posts_comments_count_nonneg CHECK (comments_count >= 0);

ALTER TABLE auth.users
    ADD CONSTRAINT users_followers_count_nonneg CHECK (followers_count >= 0),
    ADD CONSTRAINT users_posts_count_nonneg     CHECK (posts_count >= 0);

CREATE OR REPLACE FUNCTION public.post_likes_count_maintain() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        UPDATE post.posts SET likes_count = likes_count + 1 WHERE id = NEW.post_id;
    ELSE
        UPDATE post.posts SET likes_count = likes_count - 1 WHERE id = OLD.post_id;
    END IF;
    RETURN NULL;
END;
$$;

CREATE TRIGGER post_likes_count_maintain
    AFTER INSERT OR DELETE ON post.post_likes
    FOR EACH ROW EXECUTE FUNCTION public.post_likes_count_maintain();

CREATE OR REPLACE FUNCTION public.comments_count_maintain() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.status = 'active' THEN
            UPDATE post.posts SET comments_count = comments_count + 1 WHERE id = NEW.post_id;
        END IF;
    ELSIF TG_OP = 'DELETE' THEN
        IF OLD.status = 'active' THEN
            UPDATE post.posts SET comments_count = comments_count - 1 WHERE id = OLD.post_id;
        END IF;
    ELSE
        IF OLD.status = 'active' AND NEW.status <> 'active' THEN
            UPDATE post.posts SET comments_count = comments_count - 1 WHERE id = NEW.post_id;
        ELSIF OLD.status <> 'active' AND NEW.status = 'active' THEN
            UPDATE post.posts SET comments_count = comments_count + 1 WHERE id = NEW.post_id;
        END IF;
    END IF;
    RETURN NULL;
END;
$$;

CREATE TRIGGER comments_count_maintain
    AFTER INSERT OR DELETE OR UPDATE OF status ON comment.comments
    FOR EACH ROW EXECUTE FUNCTION public.comments_count_maintain();

CREATE OR REPLACE FUNCTION public.subscriptions_count_maintain() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        UPDATE auth.users SET followers_count = followers_count + 1 WHERE id = NEW.following_id;
    ELSE
        UPDATE auth.users SET followers_count = followers_count - 1 WHERE id = OLD.following_id;
    END IF;
    RETURN NULL;
END;
$$;

CREATE TRIGGER subscriptions_count_maintain
    AFTER INSERT OR DELETE ON profile.subscriptions
    FOR EACH ROW EXECUTE FUNCTION public.subscriptions_count_maintain();

CREATE OR REPLACE FUNCTION public.posts_count_maintain() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.status = 'active' THEN
            UPDATE auth.users SET posts_count = posts_count + 1 WHERE id = NEW.author_id;
        END IF;
    ELSIF TG_OP = 'DELETE' THEN
        IF OLD.status = 'active' THEN
            UPDATE auth.users SET posts_count = posts_count - 1 WHERE id = OLD.author_id;
        END IF;
    ELSE
        IF OLD.status = 'active' AND NEW.status <> 'active' THEN
            UPDATE auth.users SET posts_count = posts_count - 1 WHERE id = NEW.author_id;
        ELSIF OLD.status <> 'active' AND NEW.status = 'active' THEN
            UPDATE auth.users SET posts_count = posts_count + 1 WHERE id = NEW.author_id;
        END IF;
    END IF;
    RETURN NULL;
END;
$$;

CREATE TRIGGER posts_count_maintain
    AFTER INSERT OR DELETE OR UPDATE OF status ON post.posts
    FOR EACH ROW EXECUTE FUNCTION public.posts_count_maintain();

UPDATE post.posts p SET likes_count = (SELECT count(*) FROM post.post_likes l WHERE l.post_id = p.id);
UPDATE post.posts p SET comments_count = (SELECT count(*) FROM comment.comments c WHERE c.post_id = p.id AND c.status = 'active');
UPDATE auth.users u SET followers_count = (SELECT count(*) FROM profile.subscriptions s WHERE s.following_id = u.id);
UPDATE auth.users u SET posts_count = (SELECT count(*) FROM post.posts p WHERE p.author_id = u.id AND p.status = 'active');

GRANT SELECT (followers_count, posts_count) ON auth.users TO microblog_profile;
