# Инструкция по использованию хранилищ MicroBlog

Версия: 2.0 (16.12.2026)
Область действия: продуктовые Go-сервисы в namespace `microblog`
Инфраструктура: PostgreSQL (`database`), Redis (`cache`), RabbitMQ (`queue`), MinIO (`storage`)

## Изменения относительно версии 1.0

1. Добавлен раздел 3.3 «Общий пакет `internal/mq`»: шинный код вынесен в Golden Path
   (`templates/go-service/internal/mq/mq.go`); новые сервисы получают его автоматически.
2. Уточнён контракт креденшелов RabbitMQ: логин `microblog`, пароль — только из Secret
   `microblog-secret`; ConfigMap `microblog-config` креденшелы не содержит.
3. Зафиксирован контракт события `mq.Event` и порядок издателя
   COMMIT → publish → publisher-confirm → HTTP 2xx (реализовано в post-service, `post.created`).
4. Redis: зафиксированы `maxmemory 256mb` и `appendfsync everysec` (защита от OOM-kill).
5. RabbitMQ: `disk_free_limit.absolute` снижен до 200MB (при PVC 1Gi прежнее значение 1GB
   создавало риск ложного disk-alarm и блокировки издателей).
6. CronJob `refresh-post-engagement-mv` закодифицирован в Git (`db/job.yaml`), образ `postgres:16`.
7. Добавлен раздел 5 «Сессии и токены»: login возвращает `access_token`;
   валидация сессии — `GET /internal/session`.
8. Добавлен раздел 9 «Известные ограничения»: отсутствие DLX и потребителей,
   нескозной `trace_id`, отсутствие backup-политики (решение команды).

---

## 0. Общие правила

1. Все параметры подключения берутся **только из переменных окружения**.
   Они доставляются в под через `envFrom` из ConfigMap `microblog-config`
   и Secret `microblog-secret` (namespace `microblog`).
2. Хардкод хостов, портов и паролей в коде запрещён.
3. Креденшелы (логины/пароли) живут **только в Secret**; ConfigMap содержит лишь хосты,
   порты и имена бакетов/очередей.
4. Контракт переменных:

| Группа | Переменные |
|---|---|
| PostgreSQL | `POSTGRES_HOST`, `POSTGRES_PORT`, `POSTGRES_DB`, `POSTGRES_USER`, `POSTGRES_PASSWORD` |
| Redis | `REDIS_HOST`, `REDIS_PORT`, `REDIS_PASSWORD`, `REDIS_DB_CACHE`, `REDIS_DB_SESSIONS`, `REDIS_DB_RATELIMIT` |
| RabbitMQ | `RABBITMQ_HOST`, `RABBITMQ_PORT`, `RABBITMQ_USER`, `RABBITMQ_PASSWORD`, `RABBITMQ_EXCHANGE` |
| MinIO | `MINIO_HOST`, `MINIO_PORT`, `MINIO_ROOT_USER`, `MINIO_ROOT_PASSWORD`, `MINIO_BUCKET_MEDIA`, `MINIO_BUCKET_AVATARS`, `MINIO_BUCKET_TEMP` |
| Межсервисные вызовы | `AUTH_SERVICE_URL` |

5. Любая операция считается успешной только после COMMIT в PostgreSQL
   и publisher-confirm в RabbitMQ (требование HLD «Проверка зависимостей»).

---

## 1. PostgreSQL

### 1.1 Подключение

```go
dsn := fmt.Sprintf("postgres://%s:%s@%s:%s/%s?pool_max_conns=10",
    os.Getenv("POSTGRES_USER"),
    os.Getenv("POSTGRES_PASSWORD"),
    os.Getenv("POSTGRES_HOST"),
    os.Getenv("POSTGRES_PORT"),
    os.Getenv("POSTGRES_DB"),
)
pool, err := pgxpool.New(ctx, dsn)
```

### 1.2 Схемы и роли

Каждый сервис ходит в свою схему и под своей ролью (модель прав из миграции 0007):

| Сервис | Роль | Схемы для записи |
|---|---|---|
| auth-service | `microblog_auth` | `auth` |
| profile-service | `microblog_profile` | `profile` |
| post-service | `microblog_post` | `post`, `media` |
| comment-логика | `microblog_comment` | `comment` |
| media-service | `microblog_media` | `media` |
| moderation | `microblog_moderation` | `moderation` |
| notification | `microblog_notification` | `notification` |
| feed / lenta | `microblog_feed` | чтение `post`, `feed` |

Запрещено: писать в чужую схему напрямую (межсервисное взаимодействие — через API или события).

### 1.3 Готовые функции БД (не reimplement в Go)

| Функция | Назначение |
|---|---|
| `auth.register_user(...)` | Регистрация с валидацией уникальности |
| `auth.assert_login_allowed(login)` | Rate limit входа; при превышении — SQLSTATE `42901` |
| `auth.record_login_attempt(login, success)` | Журнал попыток входа |
| `auth.delete_active_account(id)` | Soft-delete аккаунта |

Обработка rate limit на стороне сервиса:

```go
var pgErr *pgconn.PgError
err := pool.Exec(ctx, "SELECT auth.assert_login_allowed($1)", login)
if errors.As(err, &pgErr) && pgErr.Code == "42901" {
    w.Header().Set("Retry-After", "900")
    respond(w, 429, "LOGIN_RATE_LIMITED") // контракт HLD
    return
}
// после проверки пароля — обязательно зафиксировать попытку:
pool.Exec(ctx, "SELECT auth.record_login_attempt($1, $2)", login, passwordOK)
```

### 1.4 Полнотекстовый поиск

Колонка `post.posts.search_vector` поддерживается триггером (миграция 0013).
Сервис только читает:

```go
rows, err := pool.Query(ctx, `
    SELECT id, text FROM post.posts
    WHERE status = 'active'
      AND search_vector @@ plainto_tsquery('russian', $1)
    ORDER BY ts_rank(search_vector, plainto_tsquery('russian', $1)) DESC,
             created_at DESC
    LIMIT $2`, query, limit)
```

### 1.5 Материализованное представление и CronJob

MV `feed.post_engagement_7d` (лайки и комментарии за 7 дней) обновляет CronJob
`refresh-post-engagement-mv` каждые 10 минут (`REFRESH MATERIALIZED VIEW CONCURRENTLY`,
требует уникальный индекс `post_engagement_7d_pk`); он же чистит
`auth.login_attempts` старше 24 часов. CronJob закодифицирован в Git (`db/job.yaml`),
образ `postgres:16`. Сервисы только читают MV:

```go
pool.Query(ctx, "SELECT post_id, likes_7d, comments_7d FROM feed.post_engagement_7d WHERE post_id = ANY($1)", ids)
```

Ручная чистка `auth.login_attempts` и ручной `REFRESH` запрещены: их ведёт CronJob.

### 1.6 Что БД делает сама (триггеры) — не дублировать в Go

- Счётчики `likes_count`, `comments_count`, `posts_count`, `followers_count` (0010)
- Аудит смены статусов в `public.audit_log` (0011)
- Уведомление `new_reply` автору родительского комментария (0011)
- Запрет контента для `banned`-пользователей (0012)
- Soft-delete медиа при `status = 'deleted'` у поста (0012)
- Нормализация `parent_id` комментариев до корня ветки (0004)
- Лимит 4 медиа на пост (`post_media_limit`)

### 1.7 Типичные ошибки

- Подключение под суперпользователем `microblog` вместо роли сервиса.
- Ручная чистка `auth.login_attempts` — её делает CronJob.
- Пересчёт счётчиков в Go — приводит к гонкам; счётчики ведёт БД.
- Правка применённой миграции: раннер хранит SHA256 в `schema_migrations`
  и падает с `checksum drift`. Изменения схемы — только новой миграцией.

---

## 2. Redis

### 2.1 Назначение логических БД

| DB | Переменная | Назначение | TTL |
|---|---|---|---|
| 0 | `REDIS_DB_CACHE` | Кэш лент, списки подписчиков | 1–5 минут |
| 1 | `REDIS_DB_SESSIONS` | Сессии, blacklist JWT | 24 часа (HLD) |
| 2 | `REDIS_DB_RATELIMIT` | Окна лимитов | секунды/минуты |

### 2.2 Жёсткий контракт: TTL обязателен

Инстанс настроен на `maxmemory 256mb`, `maxmemory-policy volatile-lru`,
`appendonly yes`, `appendfsync everysec`. Эвакуируются **только ключи с TTL**;
при исчерпании `maxmemory` эвакуация graceful, а не OOM-kill.
Ключ без TTL переживёт все рестарты и никогда не будет удалён — это утечка памяти.

```go
rdb := redis.NewClient(&redis.Options{
    Addr:     net.JoinHostPort(os.Getenv("REDIS_HOST"), os.Getenv("REDIS_PORT")),
    Password: os.Getenv("REDIS_PASSWORD"),
    DB:       mustAtoi(os.Getenv("REDIS_DB_CACHE")),
})

// ПРАВИЛЬНО:
rdb.Set(ctx, "feed:"+userID, payload, 2*time.Minute)

// ЗАПРЕЩЕНО (TTL = 0 означает «бессрочно»):
rdb.Set(ctx, "feed:"+userID, payload, 0)
```

Рекомендуемый guard-враппер:

```go
func (c *Cache) Set(ctx context.Context, key string, val any, ttl time.Duration) error {
    if ttl <= 0 {
        return fmt.Errorf("TTL is mandatory, got %v for key %s", ttl, key)
    }
    return c.rdb.Set(ctx, key, val, ttl).Err()
}
```

### 2.3 Правила

- Один клиент — одна логическая БД. Не переключать `DB` на лету.
- Redis — кэш, а не БД: не хранить JSON больше 1 МБ и не использовать как очередь.
- Инвалидация кэша ленты — по событию `post.created` / `post.deleted` из RabbitMQ,
  а не по таймеру «на всякий случай».

---

## 3. RabbitMQ

### 3.1 Топология и настройки брокера

- Exchange: `microblog.events` (тип `topic`, durable). Имя берётся из `RABBITMQ_EXCHANGE`.
- Очередь: `<service-name>-queue` (durable), создаётся самим сервисом-потребителем.
- Routing keys: `post.created`, `post.updated`, `post.deleted`, `user.banned`,
  `user.deleted`, `comment.created`, `media.uploaded`.
- Настройки брокера: `vm_memory_high_watermark.relative = 0.6`,
  `disk_free_limit.absolute = 200MB` (PVC 1Gi).
- **Важно:** topic-exchange без привязанной очереди отбрасывает сообщение.
  Пока у события нет потребителя с durable-очередью, публикация не теряется на брокере,
  но и не обрабатывается никем (см. раздел 9).

### 3.2 Креденшелы

Логин `microblog`, пароль — ключ `RABBITMQ_PASSWORD` Secret `microblog-secret`.
ConfigMap креденшелы не содержит. Историческая ошибка «логин и пароль накрест»
устранена 15.12.2026; при 403 `username or password not allowed` сначала сверяй
Secret с `values.yaml` чарта RabbitMQ.

### 3.3 Общий пакет `internal/mq` (Golden Path)

Пакет живёт в шаблоне `templates/go-service/internal/mq/mq.go` и приезжает
в каждый новый сервис автоматически; для существующих сервисов выполнен rollout
(auth-service, post-service, media-service). Импорт строится от имени модуля сервиса:
`<module>/internal/mq` (например, `post_service/internal/mq` — смотри первую строку `go.mod`).

API пакета:

| Функция | Назначение |
|---|---|
| `mq.Dial(ctx)` | Соединение + publisher-channel в confirm-режиме + идемпотентная декларация exchange |
| `bus.Publish(ctx, routingKey, body)` | Публикация с ожиданием publisher-confirm (таймаут 3 с) |
| `bus.Serve(ctx, queue, routes)` | Декларация durable-очереди, биндинг ключей **из таблицы routes**, фоновый цикл потребления с ручным ack |
| `bus.Close()` | Закрытие соединения при graceful shutdown |

Контракт события `mq.Event` (JSON):

```json
{
  "type": "post.created",
  "trace_id": "41dbd6a1-ecc7-4cc5-8cf2-44accdab3fa2",
  "actor_id": "7d61f636-f480-44c6-b438-1cbaf8bd6e9e",
  "payload": {"post_id": "0997e16c-42a6-484b-a81b-0b3880a1c846", "author_id": "7d61f636-f480-44c6-b438-1cbaf8bd6e9e"},
  "created_at": "2026-12-15T14:42:03Z"
}
```

`Payload` содержит только идентификаторы и лёгкие поля; детали потребитель дочитывает
из БД/API. Время — ISO 8601, UTC.

### 3.4 Издатель (паттерн, реализован в post-service)

Порядок строго: COMMIT в PostgreSQL → `Publish` → confirm → HTTP 2xx.
Без ack брокера клиент получает 503, а не 201.

```go
ev := mq.Event{
    Type:      "post.created",
    TraceID:   uuid.NewString(),
    ActorID:   authorID.String(),
    Payload:   map[string]any{"post_id": p.ID, "author_id": authorID},
    CreatedAt: time.Now().UTC(),
}
body, _ := json.Marshal(ev)
if err := bus.Publish(r.Context(), "post.created", body); err != nil {
    writeError(w, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "Event bus unavailable")
    return
}
writeJSON(w, http.StatusCreated, dto)
```

### 3.5 Потребитель (паттерн; потребителей пока нет, см. раздел 9)

```go
bus, err := mq.Dial(ctx)
if err != nil { /* сервис не стартует: шина — жёсткая зависимость */ }
defer bus.Close()

routes := map[string]mq.Handler{
    "post.created": func(ctx context.Context, ev mq.Event) error { /* инвалидация кэша */ return nil },
    "post.deleted": func(ctx context.Context, ev mq.Event) error { /* чистка MinIO */ return nil },
}
if err := bus.Serve(ctx, "<service-name>-queue", routes); err != nil { /* fatal */ }
```

Правила потребителя:
- `autoAck = false`: `Ack` только после успешной обработки.
- Обработчики идемпотентны: возможна повторная доставка.
- `Nack(false, false)` на текущий момент **отбрасывает** сообщение (DLX не развёрнут, раздел 9).
- Событие, отсутствующее в `routes`, подтверждается и пропускается.

### 3.6 Management API и самопроверка брокера

Management UI/API — порт 15672, логин `microblog`. Внутри пода RabbitMQ **нет curl**:
запросы к API выполнять с хоста через port-forward:

```bash
kubectl port-forward -n queue pod/microblog-rabbitmq-rabbitmq-0 15672:15672 &
# пароль брать из Secret microblog-secret (ключ RABBITMQ_PASSWORD), не из истории shell
curl -s -u "microblog:$RABBITMQ_PASSWORD" http://localhost:15672/api/queues
```

### 3.7 Типичные ошибки

- `autoAck: true` — сообщение теряется при падении воркера.
- Отсутствие `DeliveryMode: Persistent` — события теряются при рестарте брокера
  (пакет `mq` ставит persistent автоматически).
- Публикация до COMMIT в PostgreSQL — событие уйдёт, а данные откатятся.
- Ожидание, что сообщение «дождётся» потребителя в exchange: без привязанной очереди оно отбрасывается.

---

## 4. MinIO (S3)

### 4.1 Бакеты

| Бакет | Переменная | Политика | Назначение |
|---|---|---|---|
| `microblog-media` | `MINIO_BUCKET_MEDIA` | `download` (публичное чтение) | Фото/видео постов |
| `microblog-avatars` | `MINIO_BUCKET_AVATARS` | `download` (публичное чтение) | Аватарки |
| `microblog-temp` | `MINIO_BUCKET_TEMP` | `private` + ILM: удаление через 1 день | Загрузка и обработка |

### 4.2 Схема загрузки медиа

1. Клиент загружает файл в `microblog-temp` (напрямую по presigned URL или через media-service).
2. Media-service валидирует тип и размер (HLD: аватар JPEG/PNG/WebP ≤ 5 МБ → обрезка 1:1,
   сжатие до 500 КБ; медиа поста: image/video/gif, до 4 на пост).
3. Объект копируется в `microblog-media` / `microblog-avatars`, копия в temp удаляется.
4. В PostgreSQL (`media.post_media.file_url`, `users.avatar_url`) сохраняется
   **только object key**, не полный URL.

```go
client, err := minio.New(os.Getenv("MINIO_HOST")+":"+os.Getenv("MINIO_PORT"), &minio.Options{
    Creds:  credentials.NewStaticV4(os.Getenv("MINIO_ROOT_USER"), os.Getenv("MINIO_ROOT_PASSWORD"), ""),
    Secure: false, // внутри кластера HTTP
})
key := uuid.NewString() + filepath.Ext(filename)
_, err = client.PutObject(ctx, os.Getenv("MINIO_BUCKET_TEMP"), key,
    file, size, minio.PutObjectOptions{ContentType: mime})
```

### 4.3 Публичный URL (media и avatars)

```go
publicURL := fmt.Sprintf("http://%s:%s/%s/%s",
    os.Getenv("MINIO_HOST"), os.Getenv("MINIO_PORT"),
    os.Getenv("MINIO_BUCKET_MEDIA"), key)
```

### 4.4 Presigned URL (temp)

```go
u, err := client.PresignedPutObject(ctx, os.Getenv("MINIO_BUCKET_TEMP"), key, 15*time.Minute)
```

### 4.5 Удаление

- Физическое удаление файлов — только по событию `post.deleted` из RabbitMQ
  (media-service-воркер). Триггер БД лишь помечает `deleted_at`.
- Эндпоинт `DELETE /api/v1/media/{mediaId}` удаляет объект и строку в БД атомарно
  (сначала БД в транзакции, затем объект, при ошибке объекта — компенсация).

### 4.6 Типичные ошибки

- Хранить полный URL в БД: смена `MINIO_HOST` сломает все ссылки.
- Загрузка сразу в `microblog-media` без валидации: бакет публичный, мусор станет доступен по URL.
- Работа с `mc` с рабочей машины: там установлен Midnight Commander.
  MinIO Client существует **только внутри пода MinIO**.

---

## 5. Сессии и токены

- `POST /api/v1/auth/login` возвращает:
  `{"access_token": "<jwt>", "token_type": "Bearer", "expires_in": 86400, "user": {...}}`.
  Ключ токена — **`access_token`** (не `token`).
- Межсервисная валидация: `GET /internal/session` auth-service с заголовком
  `Authorization: Bearer <access_token>`; пост- и прочие сервисы проксируют заголовок клиента.
- Сессии и blacklist JWT живут в Redis DB 1 (`REDIS_DB_SESSIONS`), TTL 24 часа (HLD).
- Выход (`logout`) аннулирует текущую сессию в Redis.

---

## 6. Чек-лист нового сервиса

- [ ] Читаю все параметры из env, хардкода нет.
- [ ] PostgreSQL: роль сервиса, чужие схемы не трогаю, счётчики не пересчитываю.
- [ ] Redis: у каждого ключа TTL > 0; DB выбрана по назначению.
- [ ] RabbitMQ: пакет `internal/mq` на месте (приехал из шаблона); зависимость
      `github.com/rabbitmq/amqp091-go` добавлена в `go.mod`; для издателя — `Publish` после COMMIT;
      для потребителя — `Serve` с таблицей `routes`.
- [ ] MinIO: ключи в БД, не URL; загрузка через temp; публичные URL только для media/avatars.
- [ ] HTTP-коды по контракту HLD: 429 + `Retry-After` при `42901`, 503 при недоступной зависимости.

---

## 7. Команды самопроверки (для разработчика)

```bash
# PostgreSQL: таблицы, роли, применённые миграции
kubectl exec -n database microblog-postgres-postgres-0 -- \
  psql -U microblog -d microblog -c '\dt' -c '\du'
kubectl exec -n database microblog-postgres-postgres-0 -- \
  psql -U microblog -d microblog -tAc 'SELECT version FROM schema_migrations ORDER BY version'

# Redis: ключи по БД и лимит памяти
kubectl exec -n cache microblog-redis-master-0 -- sh -c \
  'for db in 0 1 2; do echo -n "db$db: "; redis-cli -a "$REDIS_PASSWORD" --no-auth-warning -n $db DBSIZE; done'
kubectl exec -n cache microblog-redis-master-0 -- sh -c \
  'redis-cli -a "$REDIS_PASSWORD" --no-auth-warning CONFIG GET maxmemory'

# RabbitMQ: топология, очереди, соединения
kubectl exec -n queue microblog-rabbitmq-rabbitmq-0 -- rabbitmqctl list_exchanges name type durable
kubectl exec -n queue microblog-rabbitmq-rabbitmq-0 -- rabbitmqctl list_queues name messages consumers
kubectl exec -n queue microblog-rabbitmq-rabbitmq-0 -- rabbitmqctl list_connections peer_host state

# MinIO: содержимое бакетов (mc только внутри пода)
kubectl exec -n storage microblog-minio-minio-0 -- sh -c \
  'mc alias set local http://localhost:9000 "$MINIO_ROOT_USER" "$MINIO_ROOT_PASSWORD" >/dev/null; mc ls local/microblog-media'

# CronJob обновления MV и чистки login_attempts
kubectl get cronjob refresh-post-engagement-mv -n database
kubectl get jobs -n database --sort-by='.metadata.creationTimestamp' | tail -3
```

