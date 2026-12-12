package handler

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type MetricsService interface {
	Update(ctx context.Context, kind, name, rawValue string) error
	Value(ctx context.Context, kind, name string) (string, error)
	GetAll(ctx context.Context) (map[string]float64, map[string]int64, error)
}

type Handler struct {
	metrics MetricsService
	db      *pgxpool.Pool
}

func NewHandler(metrics MetricsService, db *pgxpool.Pool) *Handler {
	return &Handler{
		metrics: metrics,
		db:      db,
	}
}
