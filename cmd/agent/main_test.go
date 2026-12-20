package main

import (
	"context"
	"errors"
	"strconv"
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
				cfg := config.AgentConfig{RateLimit: 1, PollInterval: time.Second, ReportInterval: time.Second, Key: "test-key"}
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
				}, func(context.Context) map[string]float64 { return nil })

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
		cfg := config.AgentConfig{RateLimit: 1, PollInterval: time.Second, ReportInterval: time.Second}
		go runAgent(ctx, cfg, func() map[string]float64 {
			return map[string]float64{"Alloc": 21.5}
		}, func(deliveryCtx context.Context, _, _, _ string, _ []models.Metrics) error {
			starts <- time.Now()
			<-deliveryCtx.Done()
			err := deliveryCtx.Err()
			deliveryErrors <- err
			return err
		}, func(context.Context) map[string]float64 { return nil })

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

func TestAgentConcurrentReports(t *testing.T) {
	for _, limit := range []int{1, 2} {
		t.Run(strconv.Itoa(limit), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				started := make(chan []models.Metrics, 4)
				release := make(chan struct{}, 2)
				finished := make(chan struct{})
				var active atomic.Int32
				cfg := config.AgentConfig{RateLimit: limit, PollInterval: time.Second, ReportInterval: time.Second}

				go func() {
					defer close(finished)
					runAgent(ctx, cfg, func() map[string]float64 {
						return map[string]float64{"Alloc": 42}
					}, func(ctx context.Context, _, _, _ string, batch []models.Metrics) error {
						active.Add(1)
						defer active.Add(-1)
						started <- batch
						select {
						case <-release:
							return nil
						case <-ctx.Done():
							return ctx.Err()
						}
					}, func(context.Context) map[string]float64 {
						return map[string]float64{"TotalMemory": 100, "FreeMemory": 50, "CPUutilization1": 12}
					})
				}()

				first := <-started
				synctest.Wait()
				require.Equal(t, int32(limit), active.Load())
				time.Sleep(2 * time.Second)
				synctest.Wait()
				require.Equal(t, int32(limit), active.Load())
				if limit == 1 {
					require.Empty(t, started)
					release <- struct{}{}
				}
				second := <-started

				var runtimeBatch, systemBatch []models.Metrics
				for _, batch := range [][]models.Metrics{first, second} {
					for _, metric := range batch {
						if metric.ID == "PollCount" {
							runtimeBatch = batch
						}
						if metric.ID == "TotalMemory" {
							systemBatch = batch
						}
					}
				}
				require.Len(t, runtimeBatch, 2)
				require.Len(t, systemBatch, 3)
				for _, metric := range runtimeBatch {
					if metric.ID == "PollCount" {
						require.Equal(t, models.Counter, metric.MType)
						require.NotNil(t, metric.Delta)
						require.EqualValues(t, 2, *metric.Delta)
					} else {
						require.Equal(t, "Alloc", metric.ID)
						require.Equal(t, models.Gauge, metric.MType)
						require.NotNil(t, metric.Value)
						require.Equal(t, float64(42), *metric.Value)
					}
				}
				wantSystem := map[string]float64{"TotalMemory": 100, "FreeMemory": 50, "CPUutilization1": 12}
				for _, metric := range systemBatch {
					require.Equal(t, models.Gauge, metric.MType)
					require.NotNil(t, metric.Value)
					want, ok := wantSystem[metric.ID]
					require.True(t, ok, metric.ID)
					require.Equal(t, want, *metric.Value)
					delete(wantSystem, metric.ID)
				}
				require.Empty(t, wantSystem)

				cancel()
				<-finished
				synctest.Wait()
				require.Zero(t, active.Load())
			})
		})
	}
}

func TestSystemReportRetryPreservesIDAndMetrics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		type report struct {
			id    string
			batch []models.Metrics
		}
		reports := make(chan report, 2)
		cfg := config.AgentConfig{RateLimit: 2, PollInterval: time.Second, ReportInterval: time.Second}
		var systemCalls atomic.Int32
		go runAgent(ctx, cfg, func() map[string]float64 {
			return map[string]float64{"Alloc": 1}
		}, func(_ context.Context, _, id, _ string, batch []models.Metrics) error {
			if len(batch) == 1 && batch[0].ID == "TotalMemory" {
				count := systemCalls.Add(1)
				if count <= 2 {
					reports <- report{id: id, batch: batch}
				}
				if count == 1 {
					return errors.New("temporary error")
				}
			}
			return nil
		}, func(context.Context) map[string]float64 {
			return map[string]float64{"TotalMemory": 100 + float64(systemCalls.Load())}
		})

		first := <-reports
		second := <-reports
		require.NotEmpty(t, first.id)
		require.Equal(t, first, second)
		cancel()
	})
}

func TestCollectRuntimeStopsOnCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		requests := make(chan struct{})
		snapshots := make(chan map[string]float64)
		finished := make(chan struct{})
		var count atomic.Int32
		go func() {
			defer close(finished)
			collectRuntime(ctx, func() map[string]float64 {
				return map[string]float64{"Alloc": float64(count.Add(1))}
			}, requests, snapshots)
		}()

		metrics, ok := requestRuntimeMetrics(ctx, requests, snapshots)
		require.True(t, ok)
		require.Equal(t, float64(1), metrics["Alloc"])

		requests <- struct{}{}
		synctest.Wait()
		require.EqualValues(t, 2, count.Load())
		cancel()
		<-finished
	})
}

func TestCollectSystemMetricsInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		snapshots := make(chan map[string]float64)
		finished := make(chan struct{})
		count := 0
		start := time.Now()
		go func() {
			defer close(finished)
			collectSystemMetrics(ctx, 2*time.Second, func(context.Context) map[string]float64 {
				count++
				return map[string]float64{"TotalMemory": float64(count)}
			}, snapshots)
		}()

		require.Equal(t, float64(1), (<-snapshots)["TotalMemory"])
		require.Zero(t, time.Since(start))
		require.Equal(t, float64(2), (<-snapshots)["TotalMemory"])
		require.Equal(t, 2*time.Second, time.Since(start))
		cancel()
		<-finished
	})
}
