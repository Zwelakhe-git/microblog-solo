GRANT SELECT (created_at) ON auth.users TO microblog_auth;

-- Preserve Profile's self-deletion route without granting direct account writes.
CREATE FUNCTION auth.delete_active_account(account_id UUID) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    UPDATE auth.users SET status = 'deleted' WHERE id = account_id AND status = 'active';
$$;

REVOKE ALL ON FUNCTION auth.delete_active_account(UUID) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION auth.delete_active_account(UUID) TO microblog_profile;
