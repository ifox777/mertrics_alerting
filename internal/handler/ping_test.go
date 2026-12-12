package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestPingHandlerUnavailableDatabase(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), "postgres://test@127.0.0.1:1/test?sslmode=disable")
	require.NoError(t, err)
	pool.Close()

	for _, tt := range []struct {
		name string
		pool *pgxpool.Pool
	}{
		{name: "no configured pool"},
		{name: "ping on closed pool", pool: pool},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHandler(nil, tt.pool)
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ping", nil)
			resp := httptest.NewRecorder()

			h.PingHandler(resp, req)

			require.Equal(t, http.StatusInternalServerError, resp.Code)
		})
	}
}

func TestPingHandlerPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_DSN to run PostgreSQL integration tests")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	defer pool.Close()

	h := NewHandler(nil, pool)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/ping", nil)
	resp := httptest.NewRecorder()

	h.PingHandler(resp, req)

	require.Equal(t, http.StatusOK, resp.Code)
}
