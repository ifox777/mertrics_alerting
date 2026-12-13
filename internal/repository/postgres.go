package repository

import (
	"cmp"
	"context"
	"errors"
	"slices"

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

const getAllSQL = `SELECT id, value, NULL::bigint FROM gauges
UNION ALL
SELECT id, NULL::double precision, value FROM counters`

const recordReportSQL = `INSERT INTO processed_reports (report_id)
VALUES ($1)
ON CONFLICT (report_id) DO NOTHING`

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

	rows, err := s.pool.Query(ctx, getAllSQL)
	if err != nil {
		return nil, nil, err
	}

	var id string
	var gauge *float64
	var counter *int64
	_, err = pgx.ForEachRow(rows, []any{&id, &gauge, &counter}, func() error {
		if gauge != nil {
			gauges[id] = *gauge
		} else {
			counters[id] = *counter
		}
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
	_, err := s.AddCounterAndGet(ctx, id, delta)
	return err
}

func (s *PostgresStorage) AddCounterAndGet(ctx context.Context, id string, delta int64) (int64, error) {
	var total int64
	err := retryPostgresTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, addCounterSQL+" RETURNING value", id, delta).Scan(&total)
	})
	if err != nil {
		return 0, err
	}
	return total, nil
}

func (s *PostgresStorage) UpdateBatch(ctx context.Context, reportID string, batch []models.Metrics) error {
	if len(batch) == 0 {
		return nil
	}

	ordered := slices.Clone(batch)
	slices.SortStableFunc(ordered, func(a, b models.Metrics) int {
		if byType := cmp.Compare(a.MType, b.MType); byType != 0 {
			return byType
		}
		return cmp.Compare(a.ID, b.ID)
	})

	return retryPostgresTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		if reportID != "" {
			result, err := tx.Exec(ctx, recordReportSQL, reportID)
			if err != nil {
				return err
			}
			if result.RowsAffected() == 0 {
				return nil
			}
		}

		for _, metric := range ordered {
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
