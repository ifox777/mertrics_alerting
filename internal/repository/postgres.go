package repository

import (
	"context"
	"errors"

	models "github.com/ifox777/metrics-alerting/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const setGaugeSQL = `INSERT INTO gauges (id, value)
VALUES ($1, $2)
ON CONFLICT (id) DO UPDATE SET value = EXCLUDED.value`

const addCounterSQL = `INSERT INTO counters (id, value)
VALUES ($1, $2)
ON CONFLICT (id) DO UPDATE SET value = counters.value + EXCLUDED.value`

type PostgresStorage struct {
	pool *pgxpool.Pool
}

func NewPostgresStorage(pool *pgxpool.Pool) *PostgresStorage {
	return &PostgresStorage{
		pool: pool,
	}
}

func (s *PostgresStorage) GetGauge(ctx context.Context, id string) (float64, error) {
	var value float64
	query := `SELECT value FROM gauges WHERE id = $1`

	err := retryPostgres(ctx, isRetryablePostgresConnection, func() error {
		return s.pool.QueryRow(ctx, query, id).Scan(&value)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrMetricNotFound
	}
	if err != nil {
		return 0, err
	}

	return value, nil
}

func (s *PostgresStorage) GetCounter(ctx context.Context, id string) (int64, error) {
	var value int64
	query := `SELECT value FROM counters WHERE id = $1`
	err := retryPostgres(ctx, isRetryablePostgresConnection, func() error {
		return s.pool.QueryRow(ctx, query, id).Scan(&value)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrMetricNotFound
	}
	if err != nil {
		return 0, err
	}
	return value, nil
}

func (s *PostgresStorage) GetAll(ctx context.Context) (map[string]float64, map[string]int64, error) {
	var gauges map[string]float64
	var counters map[string]int64

	err := retryPostgres(ctx, isRetryablePostgresConnection, func() error {
		var err error
		gauges, counters, err = s.getAll(ctx)
		return err
	})
	return gauges, counters, err
}

func (s *PostgresStorage) getAll(ctx context.Context) (map[string]float64, map[string]int64, error) {
	gauges := make(map[string]float64)
	counters := make(map[string]int64)

	queryGauges := `SELECT id, value FROM gauges`

	gaugeRows, err := s.pool.Query(ctx, queryGauges)
	if err != nil {
		return nil, nil, err
	}

	var id string
	var gauge float64
	_, err = pgx.ForEachRow(gaugeRows, []any{&id, &gauge}, func() error {
		gauges[id] = gauge
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	queryCounters := `SELECT id, value FROM counters`
	counterRows, err := s.pool.Query(ctx, queryCounters)
	if err != nil {
		return nil, nil, err
	}

	var counter int64
	_, err = pgx.ForEachRow(counterRows, []any{&id, &counter}, func() error {
		counters[id] = counter
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	return gauges, counters, nil
}

func (s *PostgresStorage) SetGauge(ctx context.Context, id string, value float64) error {
	return retryPostgresTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, setGaugeSQL, id, value)
		return err
	})
}

func (s *PostgresStorage) AddCounter(ctx context.Context, id string, delta int64) error {
	return retryPostgresTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, addCounterSQL, id, delta)
		return err
	})
}

func (s *PostgresStorage) UpdateBatch(ctx context.Context, batch []models.Metrics) error {
	return retryPostgresTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		for _, metric := range batch {
			var err error
			switch metric.MType {
			case models.Gauge:
				_, err = tx.Exec(ctx, setGaugeSQL, metric.ID, *metric.Value)
			case models.Counter:
				_, err = tx.Exec(ctx, addCounterSQL, metric.ID, *metric.Delta)
			}
			if err != nil {
				return err
			}
		}

		return nil
	})
}
