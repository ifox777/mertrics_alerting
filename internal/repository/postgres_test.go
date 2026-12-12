package repository

import (
	"context"
	"crypto/rand"
	"math"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestPostgresStorageGauge(t *testing.T) {
	storage := newTestPostgresStorage(t, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	_, err := storage.GetGauge(ctx, "Alloc")
	require.ErrorIs(t, err, ErrMetricNotFound)

	require.NoError(t, storage.SetGauge(ctx, "Alloc", 10.25))
	require.NoError(t, storage.SetGauge(ctx, "Alloc", 15.75))
	value, err := storage.GetGauge(ctx, "Alloc")
	require.NoError(t, err)
	require.Equal(t, 15.75, value)

	require.NoError(t, storage.SetGauge(ctx, "Alloc", 0))
	value, err = storage.GetGauge(ctx, "Alloc")
	require.NoError(t, err)
	require.Zero(t, value)
}

func TestPostgresStorageCounter(t *testing.T) {
	storage := newTestPostgresStorage(t, 4)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	_, err := storage.GetCounter(ctx, "PollCount")
	require.ErrorIs(t, err, ErrMetricNotFound)

	require.NoError(t, storage.AddCounter(ctx, "PollCount", 10))
	require.NoError(t, storage.AddCounter(ctx, "PollCount", 5))
	total, err := storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(15), total)

	require.NoError(t, storage.AddCounter(ctx, "PollCount", -15))
	total, err = storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Zero(t, total)

	const parallelUpdates = 16
	var pending sync.WaitGroup
	for range parallelUpdates {
		pending.Go(func() {
			if err := storage.AddCounter(ctx, "PollCount", 1); err != nil {
				t.Error(err)
			}
		})
	}
	pending.Wait()

	total, err = storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(parallelUpdates), total)
}

func TestPostgresStorageGetAll(t *testing.T) {
	storage := newTestPostgresStorage(t, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	gauges, counters, err := storage.GetAll(ctx)
	require.NoError(t, err)
	require.Empty(t, gauges)
	require.Empty(t, counters)

	require.NoError(t, storage.SetGauge(ctx, "shared", 21.5))
	require.NoError(t, storage.SetGauge(ctx, "zero", 0))
	require.NoError(t, storage.AddCounter(ctx, "shared", math.MaxInt64))

	gauges, counters, err = storage.GetAll(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string]float64{"shared": 21.5, "zero": 0}, gauges)
	require.Equal(t, map[string]int64{"shared": math.MaxInt64}, counters)
}

func newTestPostgresStorage(t *testing.T, maxConns int32) *PostgresStorage {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_DSN to run PostgreSQL integration tests")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)

	admin, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	t.Cleanup(admin.Close)

	schema := pgx.Identifier{"metrics_test_" + strings.ToLower(rand.Text())}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		if err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})

	testConfig := config.Copy()
	testConfig.MaxConns = maxConns
	testConfig.MinConns = 0
	testConfig.MinIdleConns = 0
	testConfig.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, testConfig)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	require.NoError(t, Migrate(ctx, pool))
	return NewPostgresStorage(pool)
}
