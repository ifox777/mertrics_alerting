package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"

	models "github.com/ifox777/metrics-alerting/internal/model"
)

var ErrInvalidMetric = errors.New("invalid metric")

type Metrics struct {
	storage Storage
}

func NewMetrics(storage Storage) *Metrics {
	return &Metrics{
		storage: storage,
	}
}

func (m *Metrics) Update(ctx context.Context, kind, name, rawValue string) error {
	switch kind {
	case "gauge":
		gauge, err := strconv.ParseFloat(rawValue, 64)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidMetric, err)
		}
		if math.IsNaN(gauge) || math.IsInf(gauge, 0) {
			return fmt.Errorf("%w: gauge %q must be finite", ErrInvalidMetric, name)
		}
		return m.storage.SetGauge(ctx, name, gauge)
	case "counter":
		counter, err := strconv.ParseInt(rawValue, 10, 64)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidMetric, err)
		}
		_, err = m.AddCounter(ctx, name, counter)
		return err
	default:
		return fmt.Errorf("%w: unknown metric type %q", ErrInvalidMetric, kind)
	}
}

func (m *Metrics) AddCounter(ctx context.Context, name string, delta int64) (int64, error) {
	return m.storage.AddCounterAndGet(ctx, name, delta)
}

func (m *Metrics) Value(ctx context.Context, kind, name string) (string, error) {
	switch kind {
	case "gauge":
		value, err := m.storage.GetGauge(ctx, name)
		if err != nil {
			return "", err
		}
		return fmt.Sprint(value), nil
	case "counter":
		value, err := m.storage.GetCounter(ctx, name)
		if err != nil {
			return "", err
		}
		return fmt.Sprint(value), nil
	default:
		return "", fmt.Errorf("%w: unknown metric type %q", ErrInvalidMetric, kind)
	}
}

func (m *Metrics) GetAll(ctx context.Context) (map[string]float64, map[string]int64, error) {
	return m.storage.GetAll(ctx)
}

func (m *Metrics) UpdateBatch(ctx context.Context, reportID string, batch []models.Metrics) error {
	if len(batch) == 0 {
		return nil
	}
	for i, metric := range batch {
		if metric.ID == "" {
			return fmt.Errorf("%w: metric at index %d has no id", ErrInvalidMetric, i)
		}

		switch metric.MType {
		case models.Gauge:
			if metric.Value == nil || math.IsNaN(*metric.Value) || math.IsInf(*metric.Value, 0) {
				return fmt.Errorf("%w: gauge %q requires a finite value", ErrInvalidMetric, metric.ID)
			}
		case models.Counter:
			if metric.Delta == nil {
				return fmt.Errorf("%w: counter %q requires delta", ErrInvalidMetric, metric.ID)
			}
		default:
			return fmt.Errorf("%w: unknown metric type %q", ErrInvalidMetric, metric.MType)
		}
	}
	return m.storage.UpdateBatch(ctx, reportID, batch)
}
