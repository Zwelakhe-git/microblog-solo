package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"profile_service/internal/apperr"
	"profile_service/internal/reqctx"
)

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		TraceID string `json:"trace_id"`
	} `json:"error"`
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var b errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("тело ответа не JSON: %v; тело: %s", err, rec.Body.String())
	}
	return b
}

func TestParseLimit(t *testing.T) {
	cases := []struct {
		query   string
		want    int
		wantErr bool
	}{
		{"", 20, false},
		{"?limit=1", 1, false},
		{"?limit=100", 100, false},
		{"?limit=0", 0, true},
		{"?limit=101", 0, true},
		{"?limit=-5", 0, true},
		{"?limit=abc", 0, true},
		{"?limit=1.5", 0, true},
	}
	for _, c := range cases {
		t.Run(c.query, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/x"+c.query, nil)
			got, err := ParseLimit(r)
			if c.wantErr {
				if err == nil {
					t.Fatalf("ожидали ошибку, получили %d", got)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("ParseLimit = %d, %v; ожидали %d", got, err, c.want)
			}
		})
	}
}

func TestWriteError_APIError(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	ctx, h := reqctx.New(r.Context())
	h.TraceId = "trace-123"
	r = r.WithContext(ctx)
	rec := httptest.NewRecorder()

	WriteError(rec, r, apperr.NotFound("User not found"))

	if rec.Code != http.StatusNotFound {
		t.Errorf("статус = %d, ожидали 404", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	b := decodeError(t, rec)
	if b.Error.Code != "NOT_FOUND" || b.Error.Message != "User not found" || b.Error.TraceID != "trace-123" {
		t.Errorf("тело = %+v", b.Error)
	}
	if h.Err == nil {
		t.Error("ошибка не сохранена в Holder: Logger её не залогирует")
	}
}

func TestWriteError_PlainErrorIs500WithoutDetails(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	rec := httptest.NewRecorder()

	WriteError(rec, r, errors.New("pq: password authentication failed"))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("статус = %d, ожидали 500", rec.Code)
	}
	b := decodeError(t, rec)
	if b.Error.Code != "INTERNAL_ERROR" || b.Error.Message != "Server error" {
		t.Errorf("внутренняя ошибка утекла клиенту: %+v", b.Error)
	}
}

func TestWriteJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := WriteJSON(rec, http.StatusCreated, map[string]int{"a": 1}); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Errorf("статус = %d", rec.Code)
	}
	if rec.Header().Get("Content-Type") != "application/json" {
		t.Error("нет Content-Type: application/json")
	}
	if rec.Body.String() != `{"a":1}` {
		t.Errorf("тело = %s", rec.Body.String())
	}
}

func TestWriteJSON_MarshalErrorWritesNothing(t *testing.T) {
	rec := httptest.NewRecorder()
	err := WriteJSON(rec, http.StatusOK, make(chan int)) // канал не сериализуется
	if err == nil {
		t.Fatal("ожидали ошибку сериализации")
	}
	if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
		t.Error("при ошибке ничего не должно быть записано, чтобы Adapt мог ответить 500")
	}
}

func TestAdapt(t *testing.T) {
	t.Run("ошибка превращается в JSON", func(t *testing.T) {
		h := Adapt(func(w http.ResponseWriter, r *http.Request) error {
			return apperr.BadRequest("bad")
		})
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
		if rec.Code != http.StatusBadRequest || decodeError(t, rec).Error.Code != "VALIDATION_ERROR" {
			t.Fatalf("статус %d, тело %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("без ошибки ответ не трогается", func(t *testing.T) {
		h := Adapt(func(w http.ResponseWriter, r *http.Request) error {
			w.WriteHeader(http.StatusNoContent)
			return nil
		})
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
		if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
			t.Fatalf("статус %d, тело %q", rec.Code, rec.Body.String())
		}
	})
}
