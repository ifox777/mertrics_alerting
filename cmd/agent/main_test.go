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
				reports := make(chan []models.Metrics)
				results := make(chan error)
				cfg := config.AgentConfig{PollInterval: time.Second, ReportInterval: time.Second}
				go runAgent(ctx, cfg, func() map[string]float64 {
					return map[string]float64{"Alloc": float64(polls.Add(1))}
				}, func(_ string, batch []models.Metrics) error {
					select {
					case reports <- batch:
					case <-ctx.Done():
						return ctx.Err()
					}
					select {
					case err := <-results:
						return err
					case <-ctx.Done():
						return ctx.Err()
					}
				})

				nextReport := func() []models.Metrics {
					t.Helper()
					select {
					case batch := <-reports:
						return batch
					case <-ctx.Done():
						t.Fatal("agent did not send a report")
						return nil
					}
				}

				first := nextReport()
				require.Equal(t, models.Counter, first[1].MType)
				require.EqualValues(t, 2, *first[1].Delta)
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
				wantDelta := int64(*second[0].Value)
				if tt.deliveryErr == nil {
					wantDelta -= *first[1].Delta
				}
				require.Equal(t, wantDelta, *second[1].Delta)
				require.GreaterOrEqual(t, *second[0].Value, float64(10))
			})
		})
	}
}
