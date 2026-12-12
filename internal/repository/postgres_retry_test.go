package repository

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestPostgresRetryDelays(t *testing.T) {
	for _, tt := range []struct {
		code     string
		attempts []time.Duration
	}{
		{code: "08006", attempts: []time.Duration{0, time.Second, 4 * time.Second, 9 * time.Second}},
		{code: "23505", attempts: []time.Duration{0}},
	} {
		t.Run(tt.code, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				var attempts []time.Duration
				wantErr := fmt.Errorf("query: %w", &pgconn.PgError{Code: tt.code})
				err := retryPostgres(t.Context(), isRetryablePostgresConnection, func() error {
					attempts = append(attempts, time.Since(start))
					return wantErr
				})
				require.ErrorIs(t, err, wantErr)
				require.Equal(t, tt.attempts, attempts)
			})
		})
	}
}

func TestPostgresRetryStopsWhenContextExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		start := time.Now()
		attempts := 0
		err := retryPostgres(ctx, isRetryablePostgresConnection, func() error {
			attempts++
			return &pgconn.PgError{Code: "08006"}
		})
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Equal(t, 1, attempts)
		require.Equal(t, 500*time.Millisecond, time.Since(start))
	})
}

func TestPostgresTransactionRetriesBeforeCommit(t *testing.T) {
	storage := newTestPostgresStorage(t, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	attempts := 0
	err := retryPostgresTransaction(ctx, storage.pool, func(tx pgx.Tx) error {
		attempts++
		if _, err := tx.Exec(ctx, addCounterSQL, "PollCount", int64(5)); err != nil {
			return err
		}
		if attempts == 1 {
			return &pgconn.PgError{Code: "08006"}
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 2, attempts)

	total, err := storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(5), total)
}

func TestPostgresTransactionDoesNotRepeatUnknownCommit(t *testing.T) {
	storage := newTestPostgresStorage(t, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	unknownOutcome := &pgconn.PgError{Code: "08007"}
	attempts := 0
	db := postgresBeginFunc(func(ctx context.Context) (pgx.Tx, error) {
		attempts++
		tx, err := storage.pool.Begin(ctx)
		if err != nil {
			return nil, err
		}
		return txWithLostCommitResponse{Tx: tx, err: unknownOutcome}, nil
	})
	err := retryPostgresTransaction(ctx, db, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, addCounterSQL, "PollCount", int64(5))
		return err
	})
	require.ErrorIs(t, err, unknownOutcome)
	require.Equal(t, 1, attempts)

	total, err := storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(5), total)
}

type postgresBeginFunc func(context.Context) (pgx.Tx, error)

func (begin postgresBeginFunc) Begin(ctx context.Context) (pgx.Tx, error) {
	return begin(ctx)
}

type txWithLostCommitResponse struct {
	pgx.Tx
	err error
}

func (tx txWithLostCommitResponse) Commit(ctx context.Context) error {
	if err := tx.Tx.Commit(ctx); err != nil {
		return err
	}
	return tx.err
}
