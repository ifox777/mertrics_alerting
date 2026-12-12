package service

import "context"

type Storage interface {
	SetGauge(ctx context.Context, id string, value float64) error
	AddCounter(ctx context.Context, id string, delta int64) error
	GetGauge(ctx context.Context, id string) (float64, error)
	GetCounter(ctx context.Context, id string) (int64, error)
	GetAll(ctx context.Context) (map[string]float64, map[string]int64, error)
}
