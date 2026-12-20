package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ifox777/metrics-alerting/internal/config"
	models "github.com/ifox777/metrics-alerting/internal/model"
	"github.com/stretchr/testify/require"
)

func TestAgentKeepsPollingDuringDelivery(t *testing.T) {
	for _, tt := range []struct {
		name        string
		deliveryErr error
	}{
		{name: "acknowledged"},
		{name: "failed", deliveryErr: errors.New("connection failed")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				var polls atomic.Int64
				type observedReport struct {
					id    string
					key   string
					batch []models.Metrics
				}
				reports := make(chan observedReport)
				results := make(chan error)
				cfg := config.AgentConfig{PollInterval: time.Second, ReportInterval: time.Second, Key: "test-key"}
				go runAgent(ctx, cfg, func() map[string]float64 {
					return map[string]float64{"Alloc": float64(polls.Add(1))}
				}, func(deliveryCtx context.Context, _, reportID, key string, batch []models.Metrics) error {
					select {
					case reports <- observedReport{id: reportID, key: key, batch: batch}:
					case <-deliveryCtx.Done():
						return deliveryCtx.Err()
					}
					select {
					case err := <-results:
						return err
					case <-deliveryCtx.Done():
						return deliveryCtx.Err()
					}
				})

				nextReport := func() observedReport {
					t.Helper()
					select {
					case report := <-reports:
						return report
					case <-ctx.Done():
						t.Fatal("agent did not send a report")
						return observedReport{}
					}
				}

				first := nextReport()
				require.NotEmpty(t, first.id)
				require.Equal(t, cfg.Key, first.key)
				require.Equal(t, models.Counter, first.batch[1].MType)
				require.EqualValues(t, 2, *first.batch[1].Delta)
				time.Sleep(8 * time.Second)
				synctest.Wait()
				require.EqualValues(t, 10, polls.Load())
				select {
				case <-reports:
					t.Fatal("agent started another report before delivery finished")
				default:
				}

				results <- tt.deliveryErr
				second := nextReport()
				if tt.deliveryErr != nil {
					require.Equal(t, first, second)
					results <- nil
					second = nextReport()
				}
				require.NotEqual(t, first.id, second.id)
				require.Equal(t, cfg.Key, second.key)
				require.Equal(t, int64(*second.batch[0].Value)-*first.batch[1].Delta, *second.batch[1].Delta)
				require.GreaterOrEqual(t, *second.batch[0].Value, float64(10))
			})
		})
	}
}

func TestAgentStartsAnotherReportAfterDeliveryDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()

		starts := make(chan time.Time, 2)
		deliveryErrors := make(chan error, 2)
		cfg := config.AgentConfig{PollInterval: time.Second, ReportInterval: time.Second}
		go runAgent(ctx, cfg, func() map[string]float64 {
			return map[string]float64{"Alloc": 21.5}
		}, func(deliveryCtx context.Context, _, _, _ string, _ []models.Metrics) error {
			starts <- time.Now()
			<-deliveryCtx.Done()
			err := deliveryCtx.Err()
			deliveryErrors <- err
			return err
		})

		first := <-starts
		require.ErrorIs(t, <-deliveryErrors, context.DeadlineExceeded)
		require.Equal(t, 15*time.Second, time.Since(first))
		select {
		case second := <-starts:
			require.GreaterOrEqual(t, second.Sub(first), 15*time.Second)
		case <-ctx.Done():
			t.Fatal("agent did not start another report after the deadline")
		}
	})
}
