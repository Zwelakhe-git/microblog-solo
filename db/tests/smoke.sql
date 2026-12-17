\set ON_ERROR_STOP on
BEGIN;

DO $$
DECLARE
    missing text;
BEGIN
    SELECT string_agg(e.tbl, ', ') INTO missing
    FROM unnest(ARRAY['auth.users','profile.profiles','post.posts','media.post_media',
                      'comment.comments','post.post_likes','comment.comment_likes',
                      'profile.subscriptions','post.favorites','moderation.reports',
                      'notification.notifications']) AS e(tbl)
    WHERE to_regclass(e.tbl) IS NULL;
    IF missing IS NOT NULL THEN
        RAISE EXCEPTION 'T0 FAILED: missing tables %', missing;
    END IF;
END $$;

SELECT * FROM auth.register_user('11111111-1111-4111-8111-111111111111', 'alice', 'hash', 'alice', NULL, NULL, NULL);
SELECT * FROM auth.register_user('22222222-2222-4222-8222-222222222222', 'bob', 'hash', 'bob', NULL, NULL, NULL);

INSERT INTO post.posts (id, author_id, text) VALUES
    ('aaaaaaaa-0000-4000-8000-000000000001', '11111111-1111-4111-8111-111111111111', 'first post'),
    ('aaaaaaaa-0000-4000-8000-000000000002', '11111111-1111-4111-8111-111111111111', 'second post');

DO $$
BEGIN
    BEGIN
        PERFORM auth.register_user(gen_random_uuid(), 'ALICE', 'hash', 'other', NULL, NULL, NULL);
        RAISE EXCEPTION 'T1 FAILED: case-insensitive duplicate login accepted';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;
END $$;

DO $$
BEGIN
    BEGIN
        INSERT INTO profile.subscriptions (follower_id, following_id)
        VALUES ('11111111-1111-4111-8111-111111111111', '11111111-1111-4111-8111-111111111111');
        RAISE EXCEPTION 'T2 FAILED: self-subscription accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
END $$;

DO $$
DECLARE
    p post.posts%ROWTYPE;
BEGIN
    SELECT * INTO p FROM post.posts WHERE id = 'aaaaaaaa-0000-4000-8000-000000000001';
    IF p.updated_at IS NOT NULL THEN
        RAISE EXCEPTION 'T3a FAILED: updated_at is not NULL on insert';
    END IF;

    UPDATE post.posts SET text = 'edited' WHERE id = 'aaaaaaaa-0000-4000-8000-000000000001';

    SELECT * INTO p FROM post.posts WHERE id = 'aaaaaaaa-0000-4000-8000-000000000001';
    IF p.updated_at IS NULL OR p.updated_at < p.created_at THEN
        RAISE EXCEPTION 'T3b FAILED: updated_at not set by trigger';
    END IF;
END $$;

DO $$
BEGIN
    INSERT INTO media.post_media (post_id, file_url, file_type)
    SELECT 'aaaaaaaa-0000-4000-8000-000000000001', 'https://minio/m/' || g, 'image'
    FROM generate_series(1, 5) AS g;
    RAISE EXCEPTION 'T4 FAILED: 5 media files accepted';
EXCEPTION WHEN check_violation THEN NULL;
END $$;

INSERT INTO comment.comments (id, post_id, author_id, text) VALUES
    ('bbbbbbbb-0000-4000-8000-000000000001', 'aaaaaaaa-0000-4000-8000-000000000001',
     '11111111-1111-4111-8111-111111111111', 'root');
INSERT INTO comment.comments (id, post_id, author_id, text, parent_id) VALUES
    ('bbbbbbbb-0000-4000-8000-000000000002', 'aaaaaaaa-0000-4000-8000-000000000001',
     '22222222-2222-4222-8222-222222222222', 'reply', 'bbbbbbbb-0000-4000-8000-000000000001');
INSERT INTO comment.comments (id, post_id, author_id, text, parent_id) VALUES
    ('bbbbbbbb-0000-4000-8000-000000000003', 'aaaaaaaa-0000-4000-8000-000000000001',
     '11111111-1111-4111-8111-111111111111', 'reply to reply', 'bbbbbbbb-0000-4000-8000-000000000002');

DO $$
DECLARE
    c comment.comments%ROWTYPE;
BEGIN
    SELECT * INTO c FROM comment.comments WHERE id = 'bbbbbbbb-0000-4000-8000-000000000003';
    IF c.parent_id <> 'bbbbbbbb-0000-4000-8000-000000000001' THEN
        RAISE EXCEPTION 'T5 FAILED: branch not flattened, parent_id=%', c.parent_id;
    END IF;
END $$;

DO $$
BEGIN
    BEGIN
        INSERT INTO comment.comments (post_id, author_id, text, parent_id)
        VALUES ('aaaaaaaa-0000-4000-8000-000000000002', '22222222-2222-4222-8222-222222222222',
                'wrong post', 'bbbbbbbb-0000-4000-8000-000000000001');
        RAISE EXCEPTION 'T6 FAILED: cross-post parent accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
END $$;

DO $$
BEGIN
    BEGIN
        INSERT INTO moderation.reports (reporter_id, target_type, target_id, reason)
        VALUES ('11111111-1111-4111-8111-111111111111', 'post',
                'deadbeef-0000-4000-8000-000000000000', 'spam');
        RAISE EXCEPTION 'T7 FAILED: dangling report target accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;
END $$;

INSERT INTO moderation.reports (reporter_id, target_type, target_id, reason)
VALUES ('11111111-1111-4111-8111-111111111111', 'post',
        'aaaaaaaa-0000-4000-8000-000000000001', 'spam');

INSERT INTO media.post_media (post_id, file_url, file_type)
VALUES ('aaaaaaaa-0000-4000-8000-000000000001', 'https://minio/ok', 'image');

UPDATE post.posts SET status = 'deleted' WHERE id = 'aaaaaaaa-0000-4000-8000-000000000001';

DO $$
BEGIN
    IF (SELECT count(*) FROM media.post_media WHERE post_id = 'aaaaaaaa-0000-4000-8000-000000000001') <> 1 THEN
        RAISE EXCEPTION 'T8a FAILED: soft delete unexpectedly removed media';
    END IF;
END $$;

DELETE FROM post.posts WHERE id = 'aaaaaaaa-0000-4000-8000-000000000001';

DO $$
BEGIN
    IF (SELECT count(*) FROM media.post_media WHERE post_id = 'aaaaaaaa-0000-4000-8000-000000000001') <> 0 THEN
        RAISE EXCEPTION 'T8b FAILED: physical delete did not cascade to post_media';
    END IF;
    IF (SELECT count(*) FROM comment.comments WHERE post_id = 'aaaaaaaa-0000-4000-8000-000000000001') <> 0 THEN
        RAISE EXCEPTION 'T8c FAILED: physical delete did not cascade to comments';
    END IF;
    IF (SELECT count(*) FROM moderation.reports WHERE target_id = 'aaaaaaaa-0000-4000-8000-000000000001') <> 1 THEN
        RAISE EXCEPTION 'T8d FAILED: report must survive content deletion (audit)';
    END IF;
END $$;

DO $$
BEGIN
    BEGIN
        INSERT INTO notification.notifications (user_id, type, text)
        VALUES ('11111111-1111-4111-8111-111111111111', 'post', 'wrong enum');
        RAISE EXCEPTION 'T9 FAILED: content_type value accepted as notification_type';
    EXCEPTION WHEN invalid_text_representation THEN NULL;
    END;
END $$;

INSERT INTO notification.notifications (user_id, type, text)
VALUES ('11111111-1111-4111-8111-111111111111', 'new_reply', 'ok');

INSERT INTO post.post_likes (user_id, post_id) VALUES
    ('22222222-2222-4222-8222-222222222222', 'aaaaaaaa-0000-4000-8000-000000000002');
DO $$
BEGIN
    IF (SELECT likes_count FROM post.posts WHERE id = 'aaaaaaaa-0000-4000-8000-000000000002') <> 1 THEN
        RAISE EXCEPTION 'T10a FAILED: likes_count not incremented';
    END IF;
END $$;
DELETE FROM post.post_likes
WHERE user_id = '22222222-2222-4222-8222-222222222222'
  AND post_id = 'aaaaaaaa-0000-4000-8000-000000000002';
DO $$
BEGIN
    IF (SELECT likes_count FROM post.posts WHERE id = 'aaaaaaaa-0000-4000-8000-000000000002') <> 0 THEN
        RAISE EXCEPTION 'T10b FAILED: likes_count not decremented';
    END IF;
END $$;

INSERT INTO comment.comments (id, post_id, author_id, text) VALUES
    ('bbbbbbbb-0000-4000-8000-000000000010', 'aaaaaaaa-0000-4000-8000-000000000002',
     '22222222-2222-4222-8222-222222222222', 'counter probe');
DO $$
BEGIN
    IF (SELECT comments_count FROM post.posts WHERE id = 'aaaaaaaa-0000-4000-8000-000000000002') <> 1 THEN
        RAISE EXCEPTION 'T11a FAILED: comments_count not incremented';
    END IF;
    UPDATE comment.comments SET status = 'deleted' WHERE id = 'bbbbbbbb-0000-4000-8000-000000000010';
    IF (SELECT comments_count FROM post.posts WHERE id = 'aaaaaaaa-0000-4000-8000-000000000002') <> 0 THEN
        RAISE EXCEPTION 'T11b FAILED: soft delete did not decrement comments_count';
    END IF;
    DELETE FROM comment.comments WHERE id = 'bbbbbbbb-0000-4000-8000-000000000010';
    IF (SELECT comments_count FROM post.posts WHERE id = 'aaaaaaaa-0000-4000-8000-000000000002') <> 0 THEN
        RAISE EXCEPTION 'T11c FAILED: physical delete of deleted comment decremented twice';
    END IF;
END $$;

INSERT INTO profile.subscriptions (follower_id, following_id) VALUES
    ('11111111-1111-4111-8111-111111111111', '22222222-2222-4222-8222-222222222222');
DO $$
BEGIN
    IF (SELECT followers_count FROM auth.users WHERE id = '22222222-2222-4222-8222-222222222222') <> 1 THEN
        RAISE EXCEPTION 'T12a FAILED: followers_count not incremented';
    END IF;
    DELETE FROM profile.subscriptions
    WHERE follower_id = '11111111-1111-4111-8111-111111111111'
      AND following_id = '22222222-2222-4222-8222-222222222222';
    IF (SELECT followers_count FROM auth.users WHERE id = '22222222-2222-4222-8222-222222222222') <> 0 THEN
        RAISE EXCEPTION 'T12b FAILED: followers_count not decremented';
    END IF;
END $$;

DO $$
DECLARE
    base integer;
    alice uuid := '11111111-1111-4111-8111-111111111111';
    new_id uuid := 'aaaaaaaa-0000-4000-8000-000000000003';
BEGIN
    SELECT posts_count INTO base FROM auth.users WHERE id = alice;
    INSERT INTO post.posts (id, author_id, text) VALUES (new_id, alice, 'counter probe');
    IF (SELECT posts_count FROM auth.users WHERE id = alice) <> base + 1 THEN
        RAISE EXCEPTION 'T13a FAILED: posts_count not incremented';
    END IF;
    UPDATE post.posts SET status = 'deleted' WHERE id = new_id;
    IF (SELECT posts_count FROM auth.users WHERE id = alice) <> base THEN
        RAISE EXCEPTION 'T13b FAILED: soft delete did not decrement posts_count';
    END IF;
    DELETE FROM post.posts WHERE id = new_id;
    IF (SELECT posts_count FROM auth.users WHERE id = alice) <> base THEN
        RAISE EXCEPTION 'T13c FAILED: physical delete of deleted post changed posts_count';
    END IF;
END $$;

UPDATE auth.users SET status = 'banned' WHERE id = '11111111-1111-4111-8111-111111111111';
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.audit_log
        WHERE table_name = 'users'
          AND record_id = '11111111-1111-4111-8111-111111111111'
          AND action = 'UPDATE'
          AND new_values->>'status' = 'banned'
    ) THEN
        RAISE EXCEPTION 'T14 FAILED: audit log entry for user ban not found';
    END IF;
END $$;
UPDATE auth.users SET status = 'active' WHERE id = '11111111-1111-4111-8111-111111111111';

UPDATE post.posts SET status = 'deleted' WHERE id = 'aaaaaaaa-0000-4000-8000-000000000002';
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.audit_log
        WHERE table_name = 'posts'
          AND record_id = 'aaaaaaaa-0000-4000-8000-000000000002'
          AND action = 'UPDATE'
          AND new_values->>'status' = 'deleted'
    ) THEN
        RAISE EXCEPTION 'T15 FAILED: audit log entry for post deletion not found';
    END IF;
END $$;
UPDATE post.posts SET status = 'active' WHERE id = 'aaaaaaaa-0000-4000-8000-000000000002';

INSERT INTO comment.comments (id, post_id, author_id, text) VALUES
    ('cccccccc-0000-4000-8000-000000000001', 'aaaaaaaa-0000-4000-8000-000000000002',
     '11111111-1111-4111-8111-111111111111', 'root comment');

INSERT INTO comment.comments (id, post_id, author_id, text, parent_id) VALUES
    ('cccccccc-0000-4000-8000-000000000002', 'aaaaaaaa-0000-4000-8000-000000000002',
     '22222222-2222-4222-8222-222222222222', 'reply to root',
     'cccccccc-0000-4000-8000-000000000001');

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM notification.notifications
        WHERE user_id = '11111111-1111-4111-8111-111111111111'
          AND type = 'new_reply'
          AND text LIKE '%cccccccc-0000-4000-8000-000000000002%'
    ) THEN
        RAISE EXCEPTION 'T16 FAILED: new_reply notification not created';
    END IF;
END $$;

INSERT INTO comment.comments (id, post_id, author_id, text, parent_id) VALUES
    ('cccccccc-0000-4000-8000-000000000003', 'aaaaaaaa-0000-4000-8000-000000000002',
     '22222222-2222-4222-8222-222222222222', 'self reply',
     'cccccccc-0000-4000-8000-000000000002');

DO $$
DECLARE
    cnt integer;
BEGIN
    SELECT count(*) INTO cnt
    FROM notification.notifications
    WHERE user_id = '22222222-2222-4222-8222-222222222222'
      AND type = 'new_reply'
      AND text LIKE '%cccccccc-0000-4000-8000-000000000003%';

    IF cnt > 0 THEN
        RAISE EXCEPTION 'T17 FAILED: self-reply created notification';
    END IF;
END $$;

DELETE FROM comment.comments WHERE id IN (
    'cccccccc-0000-4000-8000-000000000001',
    'cccccccc-0000-4000-8000-000000000002',
    'cccccccc-0000-4000-8000-000000000003'
);
DELETE FROM notification.notifications WHERE type = 'new_reply';

UPDATE auth.users SET status = 'banned' WHERE id = '11111111-1111-4111-8111-111111111111';
DO $$
BEGIN
    BEGIN
        INSERT INTO post.posts (author_id, text) VALUES ('11111111-1111-4111-8111-111111111111', 'banned post');
        RAISE EXCEPTION 'T18 FAILED: banned user created post';
    EXCEPTION WHEN OTHERS THEN
        IF SQLERRM NOT LIKE '%banned%' THEN
            RAISE;
        END IF;
    END;
END $$;
UPDATE auth.users SET status = 'active' WHERE id = '11111111-1111-4111-8111-111111111111';

INSERT INTO post.posts (id, author_id, text) VALUES
    ('dddddddd-0000-4000-8000-000000000001', '11111111-1111-4111-8111-111111111111', 'post with media');
INSERT INTO media.post_media (post_id, file_url, file_type) VALUES
    ('dddddddd-0000-4000-8000-000000000001', 'https://minio/test', 'image');
UPDATE post.posts SET status = 'deleted' WHERE id = 'dddddddd-0000-4000-8000-000000000001';
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM media.post_media
        WHERE post_id = 'dddddddd-0000-4000-8000-000000000001' AND deleted_at IS NOT NULL) THEN
        RAISE EXCEPTION 'T19a FAILED: media not soft-deleted on status=deleted';
    END IF;
END $$;
UPDATE post.posts SET status = 'active' WHERE id = 'dddddddd-0000-4000-8000-000000000001';
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM media.post_media
        WHERE post_id = 'dddddddd-0000-4000-8000-000000000001' AND deleted_at IS NOT NULL) THEN
        RAISE EXCEPTION 'T19b FAILED: media not restored on status=active';
    END IF;
END $$;
DELETE FROM post.posts WHERE id = 'dddddddd-0000-4000-8000-000000000001';

-- T20: FTS матчит русскую лемму и обновляется при правке текста
INSERT INTO post.posts (id, author_id, text) VALUES
    ('eeeeeeee-0000-4000-8000-000000000001', '11111111-1111-4111-8111-111111111111',
     'быстрые коричневые лисы прыгают через ленивую собаку');
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM post.posts
        WHERE id = 'eeeeeeee-0000-4000-8000-000000000001'
          AND search_vector @@ to_tsquery('russian', 'лиса')
    ) THEN
        RAISE EXCEPTION 'T20a FAILED: FTS does not match russian lemma';
    END IF;
END $$;
UPDATE post.posts SET text = 'совершенно другой текст про космос'
WHERE id = 'eeeeeeee-0000-4000-8000-000000000001';
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM post.posts
        WHERE id = 'eeeeeeee-0000-4000-8000-000000000001'
          AND search_vector @@ to_tsquery('russian', 'лиса')
    ) THEN
        RAISE EXCEPTION 'T20b FAILED: stale search_vector after text update';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM post.posts
        WHERE id = 'eeeeeeee-0000-4000-8000-000000000001'
          AND search_vector @@ to_tsquery('russian', 'космос')
    ) THEN
        RAISE EXCEPTION 'T20c FAILED: new text not indexed';
    END IF;
END $$;
DELETE FROM post.posts WHERE id = 'eeeeeeee-0000-4000-8000-000000000001';

DO $$
DECLARE i int;
BEGIN
    FOR i IN 1..5 LOOP
        PERFORM auth.record_login_attempt('rate_test', false);
    END LOOP;
    BEGIN
        PERFORM auth.assert_login_allowed('rate_test');
        RAISE EXCEPTION 'T21 FAILED: 6th attempt was not blocked';
    EXCEPTION WHEN OTHERS THEN
        IF SQLSTATE <> '42901' THEN
            RAISE EXCEPTION 'T21 FAILED: wrong SQLSTATE %, expected 42901', SQLSTATE;
        END IF;
    END;
END $$;

ROLLBACK;
\echo 'ALL SCHEMA TESTS PASSED'

