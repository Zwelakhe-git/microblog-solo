GRANT USAGE ON SCHEMA auth, profile TO microblog_post;
GRANT SELECT (id, status, role) ON auth.users TO microblog_post;
GRANT SELECT (id, username, avatar_url, bio, location, created_at) ON profile.profiles TO microblog_post;
