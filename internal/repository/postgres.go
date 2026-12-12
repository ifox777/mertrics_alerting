package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStorage struct {
	pool *pgxpool.Pool
}

func NewPostgresStorage(pool *pgxpool.Pool) *PostgresStorage {
	return &PostgresStorage{
		pool: pool,
	}
}

func (s *PostgresStorage) SetGauge(ctx context.Context, id string, value float64) error {
	query := `INSERT INTO gauges (id, value) 
				VALUES ($1, $2)
				ON CONFLICT (id) DO UPDATE
				SET value = EXCLUDED.value;`
	_, err := s.pool.Exec(ctx, query, id, value)
	if err != nil {
		return err
	}
	return nil
}

func (s *PostgresStorage) GetGauge(ctx context.Context, id string) (float64, error) {
	var value float64
	query := `SELECT value FROM gauges WHERE id = $1`

	err := s.pool.QueryRow(ctx, query, id).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrMetricNotFound
	}
	if err != nil {
		return 0, err
	}

	return value, nil
}

func (s *PostgresStorage) AddCounter(ctx context.Context, id string, delta int64) error {
	query := `INSERT INTO counters (id, value)
				VALUES ($1, $2)
				ON CONFLICT (id) DO UPDATE
				SET value = counters.value + EXCLUDED.value;`
	_, err := s.pool.Exec(ctx, query, id, delta)
	if err != nil {
		return err
	}
	return nil
}

func (s *PostgresStorage) GetCounter(ctx context.Context, id string) (int64, error) {
	var value int64
	query := `SELECT value FROM counters WHERE id = $1`
	err := s.pool.QueryRow(ctx, query, id).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrMetricNotFound
	}
	if err != nil {
		return 0, err
	}
	return value, nil
}

func (s *PostgresStorage) GetAll(ctx context.Context) (map[string]float64, map[string]int64, error) {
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
