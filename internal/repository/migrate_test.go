package repository

import (
	"context"
	"testing"
	"time"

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
