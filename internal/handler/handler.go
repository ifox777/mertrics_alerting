package handler

import "github.com/jackc/pgx/v5/pgxpool"

type MetricsService interface {
	Update(kind, name, rawValue string) error
	Value(kind, name string) (string, error)
	GetAll() (map[string]float64, map[string]int64)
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
