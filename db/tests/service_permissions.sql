\set ON_ERROR_STOP on
BEGIN;

SET LOCAL ROLE microblog_auth;
SELECT * FROM auth.register_user(
    '11111111-1111-4111-8111-111111111111', 'role_test_login', 'hash',
    'role_test_user', NULL, NULL, NULL
);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM auth.users u JOIN profile.profiles p USING (id)
        WHERE u.login = 'role_test_login' AND u.password_hash = 'hash'
          AND p.username = 'role_test_user' AND u.role = 'user' AND u.status = 'active'
    ) THEN
        RAISE EXCEPTION 'Auth cannot read the registered user';
    END IF;

    BEGIN
        UPDATE profile.profiles SET bio = 'forbidden' WHERE username = 'role_test_user';
        RAISE EXCEPTION 'Auth can write directly to Profile';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;

    BEGIN
        PERFORM auth.register_user(
            '22222222-2222-4222-8222-222222222222', 'unused_login', 'hash',
            'ROLE_TEST_USER', NULL, NULL, NULL
        );
        RAISE EXCEPTION 'Registration accepted a duplicate username';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;

    IF EXISTS (SELECT 1 FROM auth.users WHERE login = 'unused_login') THEN
        RAISE EXCEPTION 'Failed registration left an account without a profile';
    END IF;
END;
$$;

SET LOCAL ROLE microblog_profile;
DO $$
BEGIN
    UPDATE profile.profiles p SET avatar_url = 'https://example.test/avatar.png'
    FROM auth.users u
    WHERE u.id = p.id AND u.status = 'active' AND p.username = 'role_test_user';
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Profile cannot update an active user avatar';
    END IF;

    BEGIN
        PERFORM password_hash FROM auth.users;
        RAISE EXCEPTION 'Profile can read password hashes';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;

    BEGIN
        UPDATE auth.users SET role = 'admin' WHERE login = 'role_test_login';
        RAISE EXCEPTION 'Profile can change account roles';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;

    BEGIN
        PERFORM auth.register_user(gen_random_uuid(), 'other_login', 'hash', 'other_profile', NULL, NULL, NULL);
        RAISE EXCEPTION 'Profile can register accounts';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
END;
$$;

SELECT auth.delete_active_account('11111111-1111-4111-8111-111111111111');
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM auth.users
        WHERE id = '11111111-1111-4111-8111-111111111111' AND status = 'deleted'
    ) THEN
        RAISE EXCEPTION 'Profile cannot soft-delete the account';
    END IF;
END;
$$;

SET LOCAL ROLE microblog_post;
INSERT INTO post.posts (id, author_id, text)
VALUES ('aaaaaaaa-0000-4000-8000-000000000001', '11111111-1111-4111-8111-111111111111', 'test');

SET LOCAL ROLE microblog_moderation;
INSERT INTO moderation.reports (reporter_id, target_type, target_id, reason)
VALUES ('11111111-1111-4111-8111-111111111111', 'post', 'aaaaaaaa-0000-4000-8000-000000000001', 'spam');

SET LOCAL ROLE microblog_feed;
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM post.posts WHERE text = 'test') THEN
        RAISE EXCEPTION 'Feed cannot read posts';
    END IF;

    BEGIN
        UPDATE post.posts SET text = 'forbidden' WHERE text = 'test';
        RAISE EXCEPTION 'Feed can edit posts';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
END;
$$;

ROLLBACK;
\echo 'ALL SERVICE PERMISSION TESTS PASSED'
