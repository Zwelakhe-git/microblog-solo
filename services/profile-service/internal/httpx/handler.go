package httpx

import (
	"errors"
	"net/http"
	"strconv"
)

type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

func Adapt(h HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			WriteError(w, r, err)
		}
	}
}

func ParseLimit(r *http.Request) (int, error) {
	l := r.URL.Query().Get("limit")
	if l == "" {
		l = "20"
	}
	limit, err := strconv.Atoi(l)
	if err != nil {
		return -1, err
	}
	if limit < 1 || limit > 100 {
		return -1, errors.New("limit must be an integer between 1 and 100")
	}
	return limit, nil
}
