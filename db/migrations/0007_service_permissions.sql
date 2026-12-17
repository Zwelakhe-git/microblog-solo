DO $$
DECLARE
    service_role text;
BEGIN
    FOREACH service_role IN ARRAY ARRAY[
        'microblog_auth', 'microblog_profile', 'microblog_post', 'microblog_comment',
        'microblog_media', 'microblog_moderation', 'microblog_notification', 'microblog_feed'
    ] LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = service_role) THEN
            EXECUTE format('CREATE ROLE %I NOLOGIN', service_role);
        END IF;
    END LOOP;
END;
$$;

GRANT USAGE ON SCHEMA public TO microblog_auth, microblog_profile, microblog_post,
    microblog_comment, microblog_media, microblog_moderation, microblog_notification, microblog_feed;

GRANT USAGE ON SCHEMA auth TO microblog_auth, microblog_profile, microblog_moderation, microblog_feed;
GRANT USAGE ON SCHEMA profile TO microblog_profile, microblog_auth, microblog_feed;
GRANT USAGE ON SCHEMA post TO microblog_post, microblog_moderation, microblog_feed;
GRANT USAGE ON SCHEMA comment TO microblog_comment, microblog_moderation;
GRANT USAGE ON SCHEMA media TO microblog_media;
GRANT USAGE ON SCHEMA moderation TO microblog_moderation;
GRANT USAGE ON SCHEMA notification TO microblog_notification;

GRANT EXECUTE ON FUNCTION auth.register_user(UUID, TEXT, TEXT, TEXT, TEXT, TEXT, TEXT) TO microblog_auth;
GRANT SELECT (id, login, password_hash, role, status), UPDATE (status) ON auth.users TO microblog_auth;
GRANT SELECT (id, username, avatar_url, bio, location) ON profile.profiles TO microblog_auth;

GRANT SELECT (id, login, role, status) ON auth.users TO microblog_profile;
GRANT SELECT ON profile.profiles TO microblog_profile;
GRANT UPDATE (username, avatar_url, bio, location) ON profile.profiles TO microblog_profile;
GRANT SELECT, INSERT, DELETE ON profile.subscriptions TO microblog_profile;

GRANT SELECT, INSERT, UPDATE, DELETE ON post.posts, post.post_likes, post.favorites TO microblog_post;
GRANT SELECT, INSERT, UPDATE, DELETE ON comment.comments, comment.comment_likes TO microblog_comment;
GRANT SELECT, INSERT, UPDATE, DELETE ON media.post_media TO microblog_media;
GRANT SELECT, INSERT, UPDATE ON moderation.reports TO microblog_moderation;
GRANT SELECT, INSERT, UPDATE ON notification.notifications TO microblog_notification;

GRANT SELECT (id) ON auth.users TO microblog_moderation;
GRANT SELECT (id) ON post.posts TO microblog_moderation;
GRANT SELECT (id) ON comment.comments TO microblog_moderation;

GRANT SELECT (id, status) ON auth.users TO microblog_feed;
GRANT SELECT ON post.posts, profile.subscriptions TO microblog_feed;
