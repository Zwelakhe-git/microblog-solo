package store

// Интеграционные тесты: работают с настоящим PostgreSQL.
// Настройки берутся из services/profile-service/.env.
// Если БД недоступна, тесты пропускаются (SKIP), а не падают.
// Каждый тест создаёт своих пользователей со случайными именами и удаляет их после себя.

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"profile_service/internal/database"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
)

var dbReady bool

func TestMain(m *testing.M) {
	_ = godotenv.Load("../../.env")

	// Защита: не пишем тестовые данные в БД кластера.
	if strings.Contains(os.Getenv("POSTGRES_HOST"), "svc.cluster.local") {
		os.Stderr.WriteString("store tests: POSTGRES_HOST указывает на кластер, интеграционные тесты пропущены\n")
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := database.Connect(ctx); err == nil {
			dbReady = true
		} else {
			os.Stderr.WriteString("store tests: БД недоступна, тесты пропущены: " + err.Error() + "\n")
		}
		cancel()
	}

	code := m.Run()
	if dbReady {
		database.Pool.Close()
	}
	os.Exit(code)
}

func needDB(t *testing.T) context.Context {
	t.Helper()
	if !dbReady {
		t.Skip("PostgreSQL недоступен")
	}
	return context.Background()
}

// createUser вставляет пользователя с заданным статусом и удаляет его после теста.
func createUser(t *testing.T, status string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	suffix := strings.ReplaceAll(id.String(), "-", "")[:12]

	_, err := database.Pool.Exec(ctx,
		`SELECT auth.register_user($1, $2, 'x', $3, NULL, NULL, NULL)`,
		id, "t"+suffix, "test_"+suffix)
	if err != nil {
		t.Fatalf("createUser: %v", err)
	}

	t.Cleanup(func() {
		if _, err := database.Pool.Exec(ctx, `DELETE FROM auth.users WHERE id = $1`, id); err != nil {
			t.Errorf("cleanup users: %v", err)
		}
	})
	if status != "active" {
		if _, err := database.Pool.Exec(ctx, `UPDATE auth.users SET status = $2 WHERE id = $1`, id, status); err != nil {
			t.Fatalf("set account status: %v", err)
		}
	}
	return id
}

// subscribe вставляет подписку с created_at «ageSec секунд назад»,
// чтобы порядок в выдаче был предсказуемым.
func subscribe(t *testing.T, follower, following uuid.UUID, ageSec int) {
	t.Helper()
	_, err := database.Pool.Exec(context.Background(),
		`INSERT INTO profile.subscriptions (follower_id, following_id, created_at)
		 VALUES ($1, $2, now() - make_interval(secs => $3))`,
		follower, following, float64(ageSec))
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
}

func countSubs(t *testing.T, follower, following uuid.UUID) int {
	t.Helper()
	var n int
	err := database.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM profile.subscriptions WHERE follower_id = $1 AND following_id = $2`,
		follower, following).Scan(&n)
	if err != nil {
		t.Fatalf("countSubs: %v", err)
	}
	return n
}

// ---------- GetUser ----------

func TestGetUser(t *testing.T) {
	ctx := needDB(t)
	active := createUser(t, "active")
	deleted := createUser(t, "deleted")

	u, err := GetUser(ctx, active)
	if err != nil || u.ID != active {
		t.Fatalf("активный: %v, %v", u.ID, err)
	}
	if _, err := GetUser(ctx, deleted); !errors.Is(err, ErrNotFound) {
		t.Errorf("удалённый: ожидали ErrNotFound, получили %v", err)
	}
	if _, err := GetUser(ctx, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("несуществующий: ожидали ErrNotFound, получили %v", err)
	}
}

// ---------- ListFollow ----------

func TestListFollow_UnknownUser(t *testing.T) {
	ctx := needDB(t)
	if _, err := ListFollow(ctx, uuid.New(), 20, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ожидали ErrNotFound, получили %v", err)
	}
}

func TestListFollow_EmptyIsEmptySliceNotNil(t *testing.T) {
	ctx := needDB(t)
	lonely := createUser(t, "active")

	list, err := ListFollow(ctx, lonely, 20, false)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list) != 0 {
		t.Fatalf("ожидали пустой срез (в JSON []), получили %#v", list)
	}
}

func TestListFollow_FollowersNewestFirstActiveOnly(t *testing.T) {
	ctx := needDB(t)
	target := createUser(t, "active")
	a := createUser(t, "active")
	b := createUser(t, "active")
	c := createUser(t, "active")
	banned := createUser(t, "banned")

	subscribe(t, a, target, 30) // самая старая
	subscribe(t, b, target, 20)
	subscribe(t, c, target, 10) // самая новая
	subscribe(t, banned, target, 5)

	list, err := ListFollow(ctx, target, 20, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []uuid.UUID{c, b, a}
	if len(list) != len(want) {
		t.Fatalf("получили %d подписчиков, ожидали %d (забаненный не должен попасть)", len(list), len(want))
	}
	for i := range want {
		if list[i].ID != want[i] {
			t.Errorf("позиция %d: %v, ожидали %v", i, list[i].ID, want[i])
		}
	}

	limited, _ := ListFollow(ctx, target, 2, false)
	if len(limited) != 2 || limited[0].ID != c || limited[1].ID != b {
		t.Errorf("limit=2: получили %v", limited)
	}
}

func TestListFollow_FollowingDirection(t *testing.T) {
	ctx := needDB(t)
	me := createUser(t, "active")
	u1 := createUser(t, "active")
	u2 := createUser(t, "active")
	fan := createUser(t, "active")

	subscribe(t, me, u1, 20)
	subscribe(t, me, u2, 10)
	subscribe(t, fan, me, 5) // подписчик, в following попасть не должен

	list, err := ListFollow(ctx, me, 20, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != u2 || list[1].ID != u1 {
		t.Fatalf("following = %v, ожидали [%v %v]", list, u2, u1)
	}
}

// ---------- Follow / Unfollow ----------

func TestFollow_CreatesAndIsIdempotent(t *testing.T) {
	ctx := needDB(t)
	me := createUser(t, "active")
	other := createUser(t, "active")

	for i := 0; i < 2; i++ {
		if err := Follow(ctx, me, other); err != nil {
			t.Fatalf("Follow #%d: %v", i+1, err)
		}
	}
	if n := countSubs(t, me, other); n != 1 {
		t.Fatalf("строк подписки: %d, ожидали 1 (нет уникального ключа на (follower_id, following_id)?)", n)
	}
}

func TestFollow_TargetMustBeActive(t *testing.T) {
	ctx := needDB(t)
	me := createUser(t, "active")
	banned := createUser(t, "banned")

	if err := Follow(ctx, me, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("несуществующий: ожидали ErrNotFound, получили %v", err)
	}
	if err := Follow(ctx, me, banned); !errors.Is(err, ErrNotFound) {
		t.Errorf("забаненный: ожидали ErrNotFound, получили %v", err)
	}
	if n := countSubs(t, me, banned); n != 0 {
		t.Error("подписка на забаненного создана")
	}
}

func TestUnfollow_RemovesAndIsIdempotent(t *testing.T) {
	ctx := needDB(t)
	me := createUser(t, "active")
	other := createUser(t, "active")
	subscribe(t, me, other, 1)

	for i := 0; i < 2; i++ {
		if err := Unfollow(ctx, me, other); err != nil {
			t.Fatalf("Unfollow #%d: %v", i+1, err)
		}
	}
	if n := countSubs(t, me, other); n != 0 {
		t.Fatalf("подписка осталась: %d", n)
	}
}

// ---------- DeleteAccount ----------

func TestDeleteAccount_HidesUser(t *testing.T) {
	ctx := needDB(t)
	me := createUser(t, "active")

	if err := DeleteAccount(ctx, me); err != nil {
		t.Fatal(err)
	}
	if _, err := GetUser(ctx, me); !errors.Is(err, ErrNotFound) {
		t.Fatalf("после удаления GetUser = %v, ожидали ErrNotFound", err)
	}
}
