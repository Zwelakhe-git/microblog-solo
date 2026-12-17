CREATE TABLE IF NOT EXISTS auth.login_attempts (
    id           BIGSERIAL PRIMARY KEY,
    login        TEXT        NOT NULL,
    success      BOOLEAN     NOT NULL,
    attempted_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS login_attempts_login_time_idx
    ON auth.login_attempts (login, attempted_at DESC);

CREATE OR REPLACE FUNCTION auth.assert_login_allowed(p_login TEXT) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF (SELECT count(*) FROM auth.login_attempts
        WHERE login = p_login AND success = false
          AND attempted_at > now() - interval '15 minutes') >= 5 THEN
        RAISE EXCEPTION 'LOGIN_RATE_LIMITED' USING ERRCODE = '42901';
    END IF;
END; $$;

CREATE OR REPLACE FUNCTION auth.record_login_attempt(p_login TEXT, p_success BOOLEAN) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    INSERT INTO auth.login_attempts (login, success) VALUES (p_login, p_success);
END; $$;

REVOKE ALL ON FUNCTION auth.assert_login_allowed(TEXT),
                      auth.record_login_attempt(TEXT, BOOLEAN) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION auth.assert_login_allowed(TEXT),
                          auth.record_login_attempt(TEXT, BOOLEAN) TO microblog_auth;
