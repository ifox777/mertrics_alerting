package repository

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func retryPostgres(ctx context.Context, shouldRetry func(error) bool, operation func() error) error {
	delays := [...]time.Duration{time.Second, 3 * time.Second, 5 * time.Second}
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		err := operation()
		if err == nil || attempt == len(delays) || !shouldRetry(err) {
			return err
		}

		timer := time.NewTimer(delays[attempt])
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func isRetryablePostgresConnection(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return strings.HasPrefix(pgErr.Code, "08")
	}

	var netErr *net.OpError
	return errors.As(err, &netErr) || errors.Is(err, pgconn.ErrConnClosed) || pgconn.SafeToRetry(err)
}

func retryPostgresTransaction(ctx context.Context, db interface {
	Begin(context.Context) (pgx.Tx, error)
}, operation func(pgx.Tx) error,
) error {
	var commitStarted bool
	return retryPostgres(ctx, func(err error) bool {
		// Once COMMIT may have reached PostgreSQL, replaying an increment can apply it twice.
		return (!commitStarted || pgconn.SafeToRetry(err)) && isRetryablePostgresConnection(err)
	}, func() error {
		commitStarted = false
		return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			err := operation(tx)
			commitStarted = err == nil
			return err
		})
	})
}
