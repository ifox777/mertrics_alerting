package service

import (
	"context"

	models "github.com/ifox777/metrics-alerting/internal/model"
)

type Storage interface {
	SetGauge(ctx context.Context, id string, value float64) error
	AddCounterAndGet(ctx context.Context, id string, delta int64) (int64, error)
	GetGauge(ctx context.Context, id string) (float64, error)
	GetCounter(ctx context.Context, id string) (int64, error)
	GetAll(ctx context.Context) (map[string]float64, map[string]int64, error)
	UpdateBatch(ctx context.Context, reportID string, batch []models.Metrics) error
}
