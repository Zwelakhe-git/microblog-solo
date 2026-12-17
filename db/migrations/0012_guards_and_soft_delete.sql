-- Guards: запрет контента для banned. Actor = author_id (posts/comments) или user_id (post_likes).
CREATE OR REPLACE FUNCTION public.check_user_active() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp, public AS $$
DECLARE
    actor uuid;
    st content_status;
BEGIN
    IF TG_TABLE_NAME = 'post_likes' THEN
        actor := NEW.user_id;
    ELSE
        actor := NEW.author_id;
    END IF;
    SELECT status INTO st FROM auth.users WHERE id = actor;
    IF st = 'banned' THEN
        RAISE EXCEPTION 'User % is banned and cannot create content', actor;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS guard_posts_banned ON post.posts;
CREATE TRIGGER guard_posts_banned BEFORE INSERT ON post.posts
    FOR EACH ROW EXECUTE FUNCTION public.check_user_active();
DROP TRIGGER IF EXISTS guard_comments_banned ON comment.comments;
CREATE TRIGGER guard_comments_banned BEFORE INSERT ON comment.comments
    FOR EACH ROW EXECUTE FUNCTION public.check_user_active();
DROP TRIGGER IF EXISTS guard_post_likes_banned ON post.post_likes;
CREATE TRIGGER guard_post_likes_banned BEFORE INSERT ON post.post_likes
    FOR EACH ROW EXECUTE FUNCTION public.check_user_active();

-- Soft delete медиа: на смену статуса поста, НЕ на физический DELETE (cascade остаётся).
ALTER TABLE media.post_media ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

CREATE OR REPLACE FUNCTION public.soft_delete_post_media() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp, public AS $$
BEGIN
    IF NEW.status = 'deleted' THEN
        UPDATE media.post_media SET deleted_at = now()
        WHERE post_id = NEW.id AND deleted_at IS NULL;
    ELSIF NEW.status = 'active' THEN
        UPDATE media.post_media SET deleted_at = NULL
        WHERE post_id = NEW.id AND deleted_at IS NOT NULL;
    END IF;
    RETURN NULL;
END;
$$;

DROP TRIGGER IF EXISTS soft_delete_media_on_post_delete ON post.posts;
DROP TRIGGER IF EXISTS soft_delete_media_on_post_status ON post.posts;
CREATE TRIGGER soft_delete_media_on_post_status AFTER UPDATE OF status ON post.posts
    FOR EACH ROW EXECUTE FUNCTION public.soft_delete_post_media();
