CREATE TABLE users (
    id            UUID           PRIMARY KEY DEFAULT gen_random_uuid(),
    username      VARCHAR(30)    NOT NULL,
    login         VARCHAR(255)   NOT NULL,
    password_hash VARCHAR(255)   NOT NULL,
    role          user_role      NOT NULL DEFAULT 'user',
    status        content_status NOT NULL DEFAULT 'active',
    avatar_url    VARCHAR(255),
    bio           VARCHAR(500),
    location      VARCHAR(200),
    created_at    TIMESTAMPTZ    NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ,

    CONSTRAINT users_username_format CHECK (username ~ '^[A-Za-z0-9_]{3,30}$'),
    CONSTRAINT users_login_format   CHECK (login ~ '^[^[:space:]]{3,255}$'),
    CONSTRAINT users_status_allowed CHECK (status IN ('active', 'deleted', 'banned'))
);

CREATE UNIQUE INDEX users_username_lower_uidx ON users (lower(username));
CREATE UNIQUE INDEX users_login_lower_uidx    ON users (lower(login));

CREATE TRIGGER users_set_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

COMMENT ON TABLE  users       IS 'Аккаунты. Физическое удаление не применяется: status=deleted|banned (soft delete).';
COMMENT ON COLUMN users.login IS 'Идентификатор для аутентификации. Уникальность регистронезависимая (users_login_lower_uidx).';
COMMENT ON CONSTRAINT users_login_format ON users IS
    'Мягкий инвариант: 3-255 символов без пробелов. Строгий формат — после согласования с командой.';
COMMENT ON COLUMN users.status IS 'hidden для аккаунта запрещён (CHECK users_status_allowed).';
