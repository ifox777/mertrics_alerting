package main

import (
	"context"
	"flag"
	"log"
	"math/rand/v2"
	"os"
	"runtime"
	"time"

	cryptorand "crypto/rand"

	"github.com/ifox777/metrics-alerting/internal/agent"
	"github.com/ifox777/metrics-alerting/internal/config"
	models "github.com/ifox777/metrics-alerting/internal/model"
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
	runAgent(context.Background(), cfg, readMetrics, send)
}

type pendingReport struct {
	id        string
	batch     []models.Metrics
	pollCount int64
}

func runAgent(ctx context.Context, cfg config.AgentConfig, collect func() map[string]float64, send func(context.Context, string, string, string, []models.Metrics) error) {
	lastPoll := time.Now()
	lastReport := lastPoll
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	metrics := collect()
	pollCount := int64(1)
	var lastSentPollCount int64
	var pending *pendingReport
	var result <-chan error

	for {
		select {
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
				metrics = collect()
				pollCount++
				lastPoll = tick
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

			go func(report *pendingReport) {
				deliveryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()

				done <- send(deliveryCtx, cfg.Address, report.id, cfg.Key, report.batch)
			}(pending)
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
