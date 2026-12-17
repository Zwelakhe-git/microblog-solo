ALTER TABLE post.posts ADD COLUMN IF NOT EXISTS search_vector tsvector;

CREATE OR REPLACE FUNCTION public.posts_search_vector_update() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp, public AS $$
BEGIN
    NEW.search_vector := to_tsvector('russian', coalesce(NEW.text, ''));
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS posts_search_vector_trg ON post.posts;
CREATE TRIGGER posts_search_vector_trg
    BEFORE INSERT OR UPDATE OF text ON post.posts
    FOR EACH ROW EXECUTE FUNCTION public.posts_search_vector_update();

UPDATE post.posts
SET search_vector = to_tsvector('russian', coalesce(text, ''))
WHERE search_vector IS NULL;

CREATE INDEX IF NOT EXISTS posts_search_idx ON post.posts USING gin(search_vector);
