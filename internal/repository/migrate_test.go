package repository

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestMigratePreservesExistingMetrics(t *testing.T) {
	storage := newTestPostgresStorage(t, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	require.NoError(t, storage.SetGauge(ctx, "Alloc", 21.5))
	require.NoError(t, storage.AddCounter(ctx, "PollCount", 15))

	require.NoError(t, Migrate(ctx, storage.pool))

	gauges, counters, err := storage.GetAll(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string]float64{"Alloc": 21.5}, gauges)
	require.Equal(t, map[string]int64{"PollCount": 15}, counters)
}

func TestMigrateRetriesConnectionLostDuringDDL(t *testing.T) {
	source := newTestPostgresPool(t, 1)
	attempts := 0
	pool := newTracedPostgresPool(t, source, postgresQueryTrace(func(conn *pgx.Conn, data pgx.TraceQueryStartData) {
		if strings.Contains(data.SQL, "CREATE TABLE gauges") {
			attempts++
			if attempts == 1 {
				_ = conn.PgConn().Conn().Close()
			}
		}
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	require.NoError(t, Migrate(ctx, pool))
	require.Equal(t, 2, attempts)
	require.NoError(t, Migrate(ctx, pool))
	require.Equal(t, 2, attempts)
	storage := NewPostgresStorage(pool)
	require.NoError(t, storage.SetGauge(ctx, "Alloc", 21.5))
}
