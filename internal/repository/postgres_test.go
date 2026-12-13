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

	models "github.com/ifox777/metrics-alerting/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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
	total, err := storage.AddCounterAndGet(ctx, "PollCount", 5)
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

	var selectCount int
	pool := newTracedPostgresPool(t, storage.pool, postgresQueryTrace(func(_ *pgx.Conn, data pgx.TraceQueryStartData) {
		if strings.HasPrefix(data.SQL, "SELECT id,") {
			selectCount++
		}
	}))
	gauges, counters, err = NewPostgresStorage(pool).GetAll(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string]float64{"shared": 21.5, "zero": 0}, gauges)
	require.Equal(t, map[string]int64{"shared": math.MaxInt64}, counters)
	require.Equal(t, 1, selectCount)
}

func TestPostgresStorageBatchUsesStableLockOrder(t *testing.T) {
	original := newTestPostgresStorage(t, 1)
	var writeOrder []string
	pool := newTracedPostgresPool(t, original.pool, postgresQueryTrace(func(_ *pgx.Conn, data pgx.TraceQueryStartData) {
		switch data.SQL {
		case addCounterSQL:
			writeOrder = append(writeOrder, "counter:"+data.Args[0].(string))
		case setGaugeSQL:
			writeOrder = append(writeOrder, "gauge:"+data.Args[0].(string))
		}
	}))
	storage := NewPostgresStorage(pool)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	first, last, other := 1.0, 3.0, 2.0
	delta := int64(5)
	batch := []models.Metrics{
		{ID: "z", MType: models.Gauge, Value: &first},
		{ID: "b", MType: models.Counter, Delta: &delta},
		{ID: "a", MType: models.Gauge, Value: &other},
		{ID: "a", MType: models.Counter, Delta: &delta},
		{ID: "z", MType: models.Gauge, Value: &last},
	}
	require.NoError(t, storage.UpdateBatch(ctx, "", batch))
	require.Equal(t, []string{"counter:a", "counter:b", "gauge:a", "gauge:z", "gauge:z"}, writeOrder)
	require.Equal(t, "z", batch[0].ID)
	value, err := storage.GetGauge(ctx, "z")
	require.NoError(t, err)
	require.Equal(t, last, value)
}

func TestPostgresStorageUpdateBatchSkipsDuplicateReport(t *testing.T) {
	storage := newTestPostgresStorage(t, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	const reportID = "report-1"
	delta := int64(5)
	batch := []models.Metrics{{ID: "PollCount", MType: models.Counter, Delta: &delta}}
	require.NoError(t, storage.AddCounter(ctx, "PollCount", 10))
	require.NoError(t, storage.UpdateBatch(ctx, reportID, batch))
	require.NoError(t, storage.UpdateBatch(ctx, reportID, batch))

	total, err := storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(15), total)

	require.NoError(t, storage.UpdateBatch(ctx, "report-2", batch))
	total, err = storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(20), total)
}

func TestPostgresStorageUpdateBatchRollsBackReportOnError(t *testing.T) {
	storage := newTestPostgresStorage(t, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	const reportID = "report-to-retry"
	const overflowCounter = "ZOverflow"
	delta, overflowDelta := int64(5), int64(1)
	batch := []models.Metrics{
		{ID: "PollCount", MType: models.Counter, Delta: &delta},
		{ID: overflowCounter, MType: models.Counter, Delta: &overflowDelta},
	}
	require.NoError(t, storage.AddCounter(ctx, "PollCount", 10))
	require.NoError(t, storage.AddCounter(ctx, overflowCounter, math.MaxInt64))

	// With the batch sorted by ID, the overflow happens after updating PollCount.
	var pgErr *pgconn.PgError
	require.ErrorAs(t, storage.UpdateBatch(ctx, reportID, batch), &pgErr)
	require.Equal(t, "22003", pgErr.Code)

	total, err := storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(10), total)

	var recorded bool
	err = storage.pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM processed_reports WHERE report_id = $1)", reportID).Scan(&recorded)
	require.NoError(t, err)
	require.False(t, recorded)

	require.NoError(t, storage.AddCounter(ctx, overflowCounter, -1))
	require.NoError(t, storage.UpdateBatch(ctx, reportID, batch))

	total, err = storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(15), total)
	total, err = storage.GetCounter(ctx, overflowCounter)
	require.NoError(t, err)
	require.Equal(t, int64(math.MaxInt64), total)
}

func newTestPostgresStorage(t *testing.T, maxConns int32) *PostgresStorage {
	t.Helper()
	pool := newTestPostgresPool(t, maxConns)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	require.NoError(t, Migrate(ctx, pool))
	return NewPostgresStorage(pool)
}

func newTestPostgresPool(t *testing.T, maxConns int32) *pgxpool.Pool {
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
	return pool
}

type postgresQueryTrace func(*pgx.Conn, pgx.TraceQueryStartData)

func (trace postgresQueryTrace) TraceQueryStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	trace(conn, data)
	return ctx
}

func (postgresQueryTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func newTracedPostgresPool(t *testing.T, source *pgxpool.Pool, trace postgresQueryTrace) *pgxpool.Pool {
	t.Helper()
	config := source.Config()
	config.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}
