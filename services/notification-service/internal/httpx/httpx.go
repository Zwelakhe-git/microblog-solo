// Package httpx — общие помощники для HTTP-ответов.
package httpx

import (
	"encoding/json"
	"errors"
	"net/http"

	"notification_service/internal/apperr"
	"notification_service/internal/reqctx"
)

// HandlerFunc — обработчик, который возвращает ошибку вместо того, чтобы писать её сам.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Adapt превращает HandlerFunc в обычный http.HandlerFunc: ошибка → JSON-ответ.
func Adapt(h HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			WriteError(w, r, err)
		}
	}
}

// WriteError пишет ошибку в формате спеки:
// {"error":{"code":"...","message":"...","trace_id":"..."}}
// Любая ошибка, кроме *apperr.APIError, становится 500 без подробностей.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, msg := http.StatusInternalServerError, "INTERNAL_ERROR", "Server error"
	var apiErr *apperr.APIError
	if errors.As(err, &apiErr) {
		status, code, msg = apiErr.Status, apiErr.Code, apiErr.Message
	}
	reqctx.SetError(r.Context(), err)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":     code,
			"message":  msg,
			"trace_id": reqctx.TraceID(r.Context()),
		},
	})
}

// WriteJSON сначала сериализует, потом пишет: при ошибке сериализации
// ничего не отправлено, и Adapt сможет ответить 500.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
	return nil
}

// DecodeJSON читает JSON-тело не больше maxBytes и запрещает неизвестные поля.
func DecodeJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return apperr.BadRequest("invalid JSON body")
	}
	return nil
}
