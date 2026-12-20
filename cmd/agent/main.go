package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"runtime"
	"time"

	cryptorand "crypto/rand"

	"github.com/ifox777/metrics-alerting/internal/agent"
	"github.com/ifox777/metrics-alerting/internal/config"
	models "github.com/ifox777/metrics-alerting/internal/model"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
)

func main() {
	cfg, err := config.ParseAgent(os.Args[1:])
	if err == flag.ErrHelp {
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	send := agent.SendBatch
	if cfg.LegacyUpdates {
		send = func(ctx context.Context, address, _, key string, batch []models.Metrics) error {
			return agent.SendLegacyBatch(ctx, address, key, batch)
		}
	}
	runAgent(context.Background(), cfg, readMetrics, send, readSystemMetrics)
}

type pendingReport struct {
	id        string
	batch     []models.Metrics
	pollCount int64
}

type deliveryJob struct {
	report *pendingReport
	done   chan<- error
}

func sendWorker(ctx context.Context, cfg config.AgentConfig, jobs <-chan deliveryJob,
	send func(context.Context, string, string, string, []models.Metrics) error,
) {
	for {
		select {
		case <-ctx.Done():
			return

		case job := <-jobs:
			deliveryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			err := send(deliveryCtx, cfg.Address, job.report.id, cfg.Key, job.report.batch)
			cancel()
			select {
			case job.done <- err:
			case <-ctx.Done():
				return
			}
		}
	}
}

func collectRuntime(ctx context.Context, collect func() map[string]float64,
	requests <-chan struct{}, snapshots chan<- map[string]float64,
) {
	for {
		select {
		case <-ctx.Done():
			return

		case <-requests:
			metrics := collect()

			select {
			case snapshots <- metrics:
			case <-ctx.Done():
				return

			}
		}
	}
}

func requestRuntimeMetrics(
	ctx context.Context,
	requests chan<- struct{},
	snapshots <-chan map[string]float64,
) (map[string]float64, bool) {
	select {
	case requests <- struct{}{}:
	case <-ctx.Done():
		return nil, false
	}

	select {
	case metrics := <-snapshots:
		return metrics, true
	case <-ctx.Done():
		return nil, false
	}
}

func runAgent(ctx context.Context, cfg config.AgentConfig, collect func() map[string]float64, send func(context.Context, string, string, string, []models.Metrics) error, collectSystem func(context.Context) map[string]float64) {
	jobs := make(chan deliveryJob, cfg.RateLimit)
	for i := 0; i < cfg.RateLimit; i++ {
		go sendWorker(ctx, cfg, jobs, send)
	}
	requests := make(chan struct{})
	snapshots := make(chan map[string]float64)
	systemSnaphots := make(chan map[string]float64)
	go collectSystemMetrics(ctx, cfg.PollInterval, collectSystem, systemSnaphots)
	go collectRuntime(ctx, collect, requests, snapshots)

	lastPoll := time.Now()
	lastReport := lastPoll
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	metrics, ok := requestRuntimeMetrics(ctx, requests, snapshots)
	if !ok {
		return
	}

	pollCount := int64(1)
	var lastSentPollCount int64
	var pending *pendingReport
	var result <-chan error
	var systemMetrics map[string]float64
	var systemPending *pendingReport
	var systemResult <-chan error

	lastSystemReport := lastReport

	for {
		select {
		case systemMetrics = <-systemSnaphots:

		case err := <-systemResult:
			systemResult = nil

			if err != nil {
				log.Printf("send system report: %v", err)
				continue
			}

			systemPending = nil
		case <-ctx.Done():
			return
		case err := <-result:
			result = nil
			if err != nil {
				log.Printf("send report %s: %v", pending.id, err)
				if cfg.LegacyUpdates {
					pending = nil
				}
				continue
			}

			lastSentPollCount = pending.pollCount
			pending = nil

		case tick := <-ticker.C:
			if tick.Sub(lastPoll) >= cfg.PollInterval {
				metrics, ok = requestRuntimeMetrics(ctx, requests, snapshots)
				if !ok {
					return
				}
				pollCount++
				lastPoll = tick
			}

			if systemResult == nil && tick.Sub(lastSystemReport) >= cfg.ReportInterval &&
				(systemPending != nil || len(systemMetrics) > 0) {
				if systemPending == nil {
					batch := make([]models.Metrics, 0, len(systemMetrics))

					for name, value := range systemMetrics {
						batch = append(batch, models.Metrics{
							ID:    name,
							MType: models.Gauge,
							Value: &value,
						})
					}
					systemPending = &pendingReport{
						id:    cryptorand.Text(),
						batch: batch,
					}
				}

				done := make(chan error, 1)
				systemResult = done
				lastSystemReport = tick

				select {
				case jobs <- deliveryJob{
					report: systemPending,
					done:   done,
				}:
				case <-ctx.Done():
					return
				}
			}

			if result != nil || tick.Sub(lastReport) < cfg.ReportInterval {
				continue
			}

			if pending == nil {
				batch := make([]models.Metrics, 0, len(metrics)+1)
				for name, value := range metrics {
					batch = append(batch, models.Metrics{
						ID:    name,
						MType: models.Gauge,
						Value: &value,
					})
				}

				delta := pollCount - lastSentPollCount
				batch = append(batch, models.Metrics{
					ID:    "PollCount",
					MType: models.Counter,
					Delta: &delta,
				})

				pending = &pendingReport{
					id:        cryptorand.Text(),
					batch:     batch,
					pollCount: pollCount,
				}
			}

			lastReport = tick
			done := make(chan error, 1)
			result = done

			select {
			case jobs <- deliveryJob{
				report: pending,
				done:   done,
			}:
			case <-ctx.Done():
				return
			}

		}
	}
}

func readMetrics() map[string]float64 {
	var metric runtime.MemStats
	runtime.ReadMemStats(&metric)

	return map[string]float64{
		"Alloc":         float64(metric.Alloc),
		"BuckHashSys":   float64(metric.BuckHashSys),
		"Frees":         float64(metric.Frees),
		"GCCPUFraction": float64(metric.GCCPUFraction),
		"GCSys":         float64(metric.GCSys),
		"HeapAlloc":     float64(metric.HeapAlloc),
		"HeapIdle":      float64(metric.HeapIdle),
		"HeapInuse":     float64(metric.HeapInuse),
		"HeapObjects":   float64(metric.HeapObjects),
		"HeapReleased":  float64(metric.HeapReleased),
		"HeapSys":       float64(metric.HeapSys),
		"LastGC":        float64(metric.LastGC),
		"Lookups":       float64(metric.Lookups),
		"MCacheInuse":   float64(metric.MCacheInuse),
		"MCacheSys":     float64(metric.MCacheSys),
		"MSpanInuse":    float64(metric.MSpanInuse),
		"MSpanSys":      float64(metric.MSpanSys),
		"Mallocs":       float64(metric.Mallocs),
		"NextGC":        float64(metric.NextGC),
		"NumForcedGC":   float64(metric.NumForcedGC),
		"NumGC":         float64(metric.NumGC),
		"OtherSys":      float64(metric.OtherSys),
		"PauseTotalNs":  float64(metric.PauseTotalNs),
		"StackInuse":    float64(metric.StackInuse),
		"StackSys":      float64(metric.StackSys),
		"TotalAlloc":    float64(metric.TotalAlloc),
		"Sys":           float64(metric.Sys),
		"RandomValue":   rand.Float64(),
	}
}

func readSystemMetrics(ctx context.Context) map[string]float64 {
	metrics := make(map[string]float64)

	memory, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		log.Printf("read memory: %v", err)
	} else {
		metrics["TotalMemory"] = float64(memory.Total)
		metrics["FreeMemory"] = float64(memory.Free)
	}

	utilization, err := cpu.PercentWithContext(ctx, time.Second, true)
	if err != nil {
		log.Printf("read CPU: %v", err)
	} else {
		for i, value := range utilization {
			metrics[fmt.Sprintf("CPUutilization%d", i+1)] = value
		}
	}
	return metrics
}

func collectSystemMetrics(ctx context.Context, interval time.Duration, collect func(context.Context) map[string]float64, snapshots chan<- map[string]float64) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		metrics := collect(ctx)

		select {
		case snapshots <- metrics:
		case <-ctx.Done():
			return
		}

		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}
