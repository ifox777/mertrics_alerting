package repository

import (
	"context"
	"maps"
	"sync"

	models "github.com/ifox777/metrics-alerting/internal/model"
)

type MemStorage struct {
	mu               sync.Mutex
	saveMu           sync.Mutex
	gauges           map[string]float64
	counters         map[string]int64
	processedReports map[string]struct{}
}

func NewMemStorage() *MemStorage {
	return &MemStorage{
		gauges:           make(map[string]float64),
		counters:         make(map[string]int64),
		processedReports: make(map[string]struct{}),
	}
}

func (m *MemStorage) SetGauge(_ context.Context, id string, value float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gauges[id] = value
	return nil
}

func (m *MemStorage) AddCounter(ctx context.Context, id string, delta int64) error {
	_, err := m.AddCounterAndGet(ctx, id, delta)
	return err
}

func (m *MemStorage) AddCounterAndGet(_ context.Context, id string, delta int64) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counters[id] += delta
	return m.counters[id], nil
}

func (m *MemStorage) GetGauge(_ context.Context, id string) (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	value, ok := m.gauges[id]
	if !ok {
		return 0, ErrMetricNotFound
	}
	return value, nil
}

func (m *MemStorage) GetCounter(_ context.Context, id string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	value, ok := m.counters[id]
	if !ok {
		return 0, ErrMetricNotFound
	}
	return value, nil
}

func (m *MemStorage) GetAll(_ context.Context) (map[string]float64, map[string]int64, error) {
	gauges, counters := m.snapshot()
	return gauges, counters, nil
}

func (m *MemStorage) snapshot() (map[string]float64, map[string]int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.gauges), maps.Clone(m.counters)
}

func (m *MemStorage) UpdateBatch(_ context.Context, reportID string, batch []models.Metrics) error {
	if len(batch) == 0 {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if reportID != "" {
		if _, processed := m.processedReports[reportID]; processed {
			return nil
		}
	}

	for _, metric := range batch {
		switch metric.MType {
		case models.Gauge:
			m.gauges[metric.ID] = *metric.Value
		case models.Counter:
			m.counters[metric.ID] += *metric.Delta
		}
	}

	if reportID != "" {
		m.processedReports[reportID] = struct{}{}
	}
	return nil
}
