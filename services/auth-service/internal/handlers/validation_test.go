package handlers

import "testing"

func TestLoginValid(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"alice", true},                  // 5 символов — минимум
		{"a1234567890123456789", true},   // 20 символов — максимум
		{"user.name_1!", true},           // разрешённые спецсимволы
		{"abcd", false},                  // 4 символа
		{"a12345678901234567890", false}, // 21 символ
		{"1alice", false},                // начинается с цифры
		{"_alice", false},                // начинается со спецсимвола
		{"ali ce", false},                // пробел
		{"alice?", false},                // ? разрешён только в пароле
		{"алиса", false},                 // кириллица
		{"", false},
	}
	for _, c := range cases {
		if got := loginValid(c.in); got != c.want {
			t.Errorf("loginValid(%q) = %v, ожидали %v", c.in, got, c.want)
		}
	}
}

func TestPasswordValid(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"abc", true},               // 3 символа — минимум
		{"abcdefghijklmn1", true},   // 15 символов — максимум
		{"p@$$w0rd!?&%._", true},    // все разрешённые спецсимволы
		{"123", true},               // только цифры допустимы
		{"ab", false},               // 2 символа
		{"abcdefghijklmn12", false}, // 16 символов
		{"pass word", false},        // пробел
		{"pass#", false},            // # не разрешён
		{"пароль", false},           // кириллица
		{"", false},
	}
	for _, c := range cases {
		if got := passwordValid(c.in); got != c.want {
			t.Errorf("passwordValid(%q) = %v, ожидали %v", c.in, got, c.want)
		}
	}
}
