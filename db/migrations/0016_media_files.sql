-- Все загруженные файлы media-service. Файл загружается раньше, чем создаётся пост,
-- поэтому в media.post_media (post_id NOT NULL) ему места нет: там запись появляется
-- только при прикреплении к посту, с тем же id, что и здесь.
CREATE TABLE media.files (
    id           UUID         PRIMARY KEY,
    owner_id     UUID         NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    object_key   VARCHAR(255) NOT NULL UNIQUE,
    content_type VARCHAR(100) NOT NULL,
    file_type    VARCHAR(50)  NOT NULL,
    size_bytes   BIGINT       NOT NULL,
    purpose      VARCHAR(20),
    post_id      UUID         REFERENCES post.posts(id) ON DELETE CASCADE,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT files_type_allowed    CHECK (file_type IN ('image', 'video', 'gif')),
    CONSTRAINT files_size_positive   CHECK (size_bytes > 0),
    CONSTRAINT files_purpose_allowed CHECK (purpose IS NULL OR purpose IN ('avatar', 'post')),
    CONSTRAINT files_post_purpose    CHECK ((purpose = 'post') = (post_id IS NOT NULL))
);

COMMENT ON COLUMN media.files.purpose IS
    'NULL — загружен и ни к чему не прикреплён (виден только владельцу); avatar — аватар; post — прикреплён к post_id.';

CREATE INDEX files_owner_idx ON media.files (owner_id);
-- у пользователя не больше одного аватара
CREATE UNIQUE INDEX files_one_avatar_per_owner ON media.files (owner_id) WHERE purpose = 'avatar';

GRANT SELECT, INSERT, UPDATE, DELETE ON media.files TO microblog_media;
