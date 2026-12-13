package repository

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	models "github.com/ifox777/metrics-alerting/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemStorage_SetGauge(t *testing.T) {
	memStorage := NewMemStorage()

	require.NoError(t, memStorage.SetGauge(t.Context(), "temperature", 21.5))
	require.NoError(t, memStorage.SetGauge(t.Context(), "temperature", 22.5))
	assert.Equal(t, 22.5, memStorage.gauges["temperature"])
}

func TestMemStorage_SetCounter(t *testing.T) {
	memStorage := NewMemStorage()

	require.NoError(t, memStorage.AddCounter(t.Context(), "PollCount", 2))
	require.NoError(t, memStorage.AddCounter(t.Context(), "PollCount", 3))

	assert.Equal(t, int64(5), memStorage.counters["PollCount"])
}

func TestMemStorage_GetGauge(t *testing.T) {
	memStorage := NewMemStorage()
	require.NoError(t, memStorage.SetGauge(t.Context(), "temperature", 21.5))
	require.NoError(t, memStorage.SetGauge(t.Context(), "zero", 0))

	tests := []struct {
		name  string
		id    string
		value float64
		err   error
	}{
		{"saved 21.5", "temperature", 21.5, nil},
		{"saved 0", "zero", 0, nil},
		{"No name", "missing", 0, ErrMetricNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value, err := memStorage.GetGauge(t.Context(), tt.id)

			assert.Equal(t, tt.value, value)
			require.ErrorIs(t, err, tt.err)
		})
	}
}

func TestMemStorage_GetCounter(t *testing.T) {
	memStorage := NewMemStorage()
	require.NoError(t, memStorage.AddCounter(t.Context(), "PollCount", 2))
	require.NoError(t, memStorage.AddCounter(t.Context(), "PollCount", 3))
	require.NoError(t, memStorage.AddCounter(t.Context(), "zero", 0))

	tests := []struct {
		name  string
		id    string
		value int64
		err   error
	}{
		{"saved sum", "PollCount", 5, nil},
		{"saved zero", "zero", 0, nil},
		{"missing", "missing", 0, ErrMetricNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value, err := memStorage.GetCounter(t.Context(), tt.id)

			assert.Equal(t, tt.value, value)
			require.ErrorIs(t, err, tt.err)
		})
	}
}

func TestMemStorage_GetAll(t *testing.T) {
	storage := NewMemStorage()
	require.NoError(t, storage.SetGauge(t.Context(), "gauge", 21.5))
	require.NoError(t, storage.AddCounter(t.Context(), "counter", 5))

	gauges, counters, err := storage.GetAll(t.Context())
	require.NoError(t, err)

	require.Equal(t, map[string]float64{"gauge": 21.5}, gauges)
	require.Equal(t, map[string]int64{"counter": 5}, counters)

	gauges["gauge"] = 999
	counters["counter"] = 1000
	gaugeValue, err := storage.GetGauge(t.Context(), "gauge")
	require.NoError(t, err)
	counterValue, err := storage.GetCounter(t.Context(), "counter")
	require.NoError(t, err)
	assert.Equal(t, 21.5, gaugeValue)
	assert.Equal(t, int64(5), counterValue)
}

func TestMemStorageUpdateBatchSkipsDuplicateReport(t *testing.T) {
	ctx := t.Context()
	storage := NewMemStorage()
	require.NoError(t, storage.AddCounter(ctx, "PollCount", 10))

	delta := int64(5)
	batch := []models.Metrics{{ID: "PollCount", MType: models.Counter, Delta: &delta}}
	const concurrentRequests = 8
	var pending sync.WaitGroup
	for range concurrentRequests {
		pending.Go(func() {
			assert.NoError(t, storage.UpdateBatch(ctx, "report-1", batch))
		})
	}
	pending.Wait()

	total, err := storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(15), total)

	require.NoError(t, storage.UpdateBatch(ctx, "", batch))
	require.NoError(t, storage.UpdateBatch(ctx, "", batch))
	total, err = storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(25), total)
}

func TestMemStorageUpdateAndSaveDoesNotRecordReportOnSaveFailure(t *testing.T) {
	ctx := t.Context()
	storage := NewMemStorage()
	require.NoError(t, storage.AddCounter(ctx, "PollCount", 10))

	delta := int64(5)
	batch := []models.Metrics{{ID: "PollCount", MType: models.Counter, Delta: &delta}}
	update := func(next *MemStorage) error {
		return next.UpdateBatch(ctx, "report-1", batch)
	}

	dir := filepath.Join(t.TempDir(), "snapshots")
	path := filepath.Join(dir, "metrics.json")
	require.ErrorIs(t, storage.UpdateAndSave(path, update), ErrSaveSnapshot)

	total, err := storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(10), total)

	require.NoError(t, os.Mkdir(dir, 0o700))
	require.NoError(t, storage.UpdateAndSave(path, update))

	total, err = storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(15), total)

	require.NoError(t, storage.UpdateAndSave(path, update))
	total, err = storage.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(15), total)

	restored := NewMemStorage()
	require.NoError(t, restored.LoadFromFile(path))
	total, err = restored.GetCounter(ctx, "PollCount")
	require.NoError(t, err)
	require.Equal(t, int64(15), total)
}

func TestSaveToFileCounter(t *testing.T) {
	storage := NewMemStorage()
	require.NoError(t, storage.AddCounter(t.Context(), "PollCount", 2))
	require.NoError(t, storage.AddCounter(t.Context(), "PollCount", 3))

	path := filepath.Join(t.TempDir(), "metrics.json")
	require.NoError(t, storage.SaveToFile(path))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.JSONEq(t, `[{"id":"PollCount","type":"counter","delta":5}]`, string(data))
}

func TestSaveAndLoadMetrics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metrics.json")
	source := NewMemStorage()
	require.NoError(t, source.SetGauge(t.Context(), "Alloc", 0))
	require.NoError(t, source.AddCounter(t.Context(), "PollCount", 5))
	require.NoError(t, source.SaveToFile(path))

	restored := NewMemStorage()
	require.NoError(t, restored.LoadFromFile(path))
	require.NoError(t, restored.LoadFromFile(path))

	gauges, counters, err := restored.GetAll(t.Context())
	require.NoError(t, err)
	require.Equal(t, map[string]float64{"Alloc": 0}, gauges)
	require.Equal(t, map[string]int64{"PollCount": 5}, counters)
}
