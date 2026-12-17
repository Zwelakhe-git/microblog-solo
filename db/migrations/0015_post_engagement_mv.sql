CREATE SCHEMA IF NOT EXISTS feed;
GRANT USAGE ON SCHEMA feed TO microblog_feed;
GRANT CREATE ON SCHEMA feed TO microblog_feed;

CREATE MATERIALIZED VIEW IF NOT EXISTS feed.post_engagement_7d AS
SELECT p.id AS post_id,
       count(DISTINCT l.user_id) AS likes_7d,
       count(DISTINCT c.id)      AS comments_7d
FROM post.posts p
LEFT JOIN post.post_likes l  ON l.post_id = p.id AND l.created_at > now() - interval '7 days'
LEFT JOIN comment.comments c ON c.post_id = p.id AND c.status = 'active'
                            AND c.created_at > now() - interval '7 days'
WHERE p.status = 'active'
GROUP BY p.id;

CREATE UNIQUE INDEX IF NOT EXISTS post_engagement_7d_pk
    ON feed.post_engagement_7d (post_id);

GRANT SELECT ON feed.post_engagement_7d TO microblog_feed;
