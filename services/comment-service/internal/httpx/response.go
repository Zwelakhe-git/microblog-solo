package httpx

import (
	"comment_service/internal/apperr"
	"comment_service/internal/reqctx"
	"encoding/json"
	"errors"
	"net/http"
)

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	code := "INTERNAL_ERROR"
	msg := "Server error"

	var apiErr *apperr.APIError
	if errors.As(err, &apiErr) {
		status = apiErr.Status
		code = apiErr.Code
		msg = apiErr.Message
	}

	reqctx.SetError(r.Context(), err)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":     code,
			"message":  msg,
			"trace_id": reqctx.TraceId(r.Context()),
		},
	})
}

func WriteJSON(w http.ResponseWriter, status int, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(body)
	return nil
}
