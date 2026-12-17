package store

import (
	"strconv"

	"github.com/jackc/pgx/v5"
)

var errNoRows = pgx.ErrNoRows

func itoa(n int) string { return strconv.Itoa(n) }
