package auth

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func setSecret(t *testing.T) {
	t.Helper()
	t.Setenv("JWT_SECRET", "test-secret")
}

// ---------- пароли ----------

func TestHashPassword_VerifyRoundTrip(t *testing.T) {
	hash, err := HashPassword("Secret_1")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	ok, err := VerifyPassword("Secret_1", hash)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(правильный) = %v, %v; ожидали true, nil", ok, err)
	}
}

func TestVerifyPassword_WrongPassword(t *testing.T) {
	hash, _ := HashPassword("Secret_1")
	ok, err := VerifyPassword("Secret_2", hash)
	if err != nil || ok {
		t.Fatalf("VerifyPassword(неправильный) = %v, %v; ожидали false, nil", ok, err)
	}
}

func TestHashPassword_SaltIsRandom(t *testing.T) {
	h1, _ := HashPassword("same")
	h2, _ := HashPassword("same")
	if h1 == h2 {
		t.Fatal("одинаковый пароль дал одинаковый хеш: соль не случайная")
	}
}

func TestVerifyPassword_MalformedStored(t *testing.T) {
	cases := map[string]string{
		"нет двоеточия": "abcdef",
		"соль не hex":   "zz:abcd",
		"хеш не hex":    "abcd:zz",
	}
	for name, stored := range cases {
		t.Run(name, func(t *testing.T) {
			ok, err := VerifyPassword("x", stored)
			if err == nil || ok {
				t.Fatalf("ожидали ошибку, получили ok=%v err=%v", ok, err)
			}
		})
	}
}

// ---------- токены ----------

func TestCreateVerifyToken_RoundTrip(t *testing.T) {
	setSecret(t)
	userID := uuid.New()

	token, ttl, err := CreateToken(userID)
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	if ttl != 24*time.Hour {
		t.Errorf("ttl = %v, ожидали 24h", ttl)
	}

	c, err := VerifyToken(token)
	if err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	if c.UserID != userID {
		t.Errorf("UserID = %v, ожидали %v", c.UserID, userID)
	}
	if c.Jti == uuid.Nil {
		t.Error("Jti пустой: VerifyToken не вернул разобранные claims")
	}
	wantExp := time.Now().Add(24 * time.Hour).Unix()
	if d := c.Exp - wantExp; d < -5 || d > 5 {
		t.Errorf("Exp = %d, ожидали ~%d", c.Exp, wantExp)
	}
}

func TestCreateToken_UniqueJti(t *testing.T) {
	setSecret(t)
	id := uuid.New()
	t1, _, _ := CreateToken(id)
	t2, _, _ := CreateToken(id)
	c1, _ := VerifyToken(t1)
	c2, _ := VerifyToken(t2)
	if c1.Jti == c2.Jti {
		t.Fatal("два токена получили одинаковый jti: logout одного разлогинит другой")
	}
}

// makeToken подписывает произвольные claims, чтобы проверить просроченный токен.
func makeToken(t *testing.T, c claims) string {
	t.Helper()
	header := b64url([]byte(`{"alg":"HS256","typ":"JWT"}`))
	p, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	unsigned := header + "." + b64url(p)
	return unsigned + "." + sign(unsigned)
}

func TestVerifyToken_Invalid(t *testing.T) {
	setSecret(t)
	valid, _, _ := CreateToken(uuid.New())
	parts := strings.Split(valid, ".")

	otherPayload := b64url([]byte(`{"sub":"` + uuid.New().String() + `","exp":9999999999}`))

	cases := map[string]string{
		"пустая строка":     "",
		"две части":         parts[0] + "." + parts[1],
		"подменён payload":  parts[0] + "." + otherPayload + "." + parts[2],
		"подменена подпись": parts[0] + "." + parts[1] + "." + b64url([]byte("forged")),
		"просрочен":         makeToken(t, claims{UserID: uuid.New(), Exp: time.Now().Add(-time.Minute).Unix(), Jti: uuid.New()}),
	}
	for name, tok := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := VerifyToken(tok); !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("ожидали ErrInvalidToken, получили %v", err)
			}
		})
	}
}

func TestVerifyToken_WrongSecret(t *testing.T) {
	setSecret(t)
	tok, _, _ := CreateToken(uuid.New())

	t.Setenv("JWT_SECRET", "другой-секрет")
	if _, err := VerifyToken(tok); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("токен с чужим секретом принят: err=%v", err)
	}
}
