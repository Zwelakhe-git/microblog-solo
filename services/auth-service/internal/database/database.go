package database

import (
	"auth_service/internal/apperr"
	"context"
	"fmt"
	"net"
	"net/url"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"

	_ "github.com/joho/godotenv/autoload"
)

var Pool *pgxpool.Pool

func Connect(ctx context.Context) error {
	host := os.Getenv("POSTGRES_HOST")
	port := os.Getenv("POSTGRES_PORT")
	user := os.Getenv("POSTGRES_USER")
	pass := os.Getenv("POSTGRES_PASSWORD")
	dbName := os.Getenv("POSTGRES_DB")
	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, pass),
		Host:     net.JoinHostPort(host, port),
		Path:     dbName,
		RawQuery: "sslmode=disable",
	}
    
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
        return fmt.Errorf("Unablet to create pool: %v", err)
	}

	if err := pool.Ping(ctx); err != nil {
        pool.Close()
        return apperr.Dependency("database not available: " + err.Error())
	}
	Pool = pool

    return nil
}
