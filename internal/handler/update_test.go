package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	models "github.com/ifox777/metrics-alerting/internal/model"
	"github.com/ifox777/metrics-alerting/internal/repository"
	"github.com/ifox777/metrics-alerting/internal/service"
	"github.com/stretchr/testify/assert"
)

type storageSpy struct {
	gaugeName                string
	gaugeValue               float64
	counterName              string
	counterDelta             int64
	gaugeCalls, counterCalls int
	batchCalls               int
	reportID                 string
	batch                    []models.Metrics
}

func (s *storageSpy) SetGauge(_ context.Context, id string, value float64) error {
	s.gaugeName = id
	s.gaugeValue = value
	s.gaugeCalls++
	return nil
}

func (s *storageSpy) AddCounterAndGet(_ context.Context, id string, delta int64) (int64, error) {
	s.counterName = id
	s.counterDelta = delta
	s.counterCalls++
	return delta, nil
}

func (s *storageSpy) GetGauge(_ context.Context, id string) (float64, error) {
	return 0, repository.ErrMetricNotFound
}

func (s *storageSpy) GetCounter(_ context.Context, id string) (int64, error) {
	return 0, repository.ErrMetricNotFound
}

func (s *storageSpy) GetAll(_ context.Context) (map[string]float64, map[string]int64, error) {
	return map[string]float64{}, map[string]int64{}, nil
}

func (s *storageSpy) UpdateBatch(_ context.Context, reportID string, batch []models.Metrics) error {
	s.batchCalls++
	s.reportID = reportID
	s.batch = batch
	return nil
}

func TestUpdateHandler(t *testing.T) {
	tests := []struct {
		name        string
		method      string
		path        string
		code        int
		wantStorage storageSpy
	}{
		{"success gauge", "POST", "/update/gauge/temperature/21.5", 200, storageSpy{gaugeName: "temperature", gaugeValue: 21.5, gaugeCalls: 1}},

		{"success counter", "POST", "/update/counter/PollCount/2", 200, storageSpy{counterName: "PollCount", counterDelta: 2, counterCalls: 1}},

		{"неправильный метод", "GET", "/update/gauge/temperature/21.5", 405, storageSpy{}},

		{"неправильный запрос 1", "POST", "/update/gauge", 404, storageSpy{}},
		{"неправильный запрос 2", "POST", "/other/gauge/temperature/1", 404, storageSpy{}},
		{"неправильный запрос 3", "POST", "/update/gauge//21.5", 404, storageSpy{}},
		{"неправильный запрос 4", "POST", "/update/unknown/temperature/1", 400, storageSpy{}},
		{"неправильный запрос 5", "POST", "/update/gauge/temperature/abc", 400, storageSpy{}},
		{"gauge NaN", "POST", "/update/gauge/temperature/NaN", 400, storageSpy{}},
		{"gauge positive infinity", "POST", "/update/gauge/temperature/+Inf", 400, storageSpy{}},
		{"gauge negative infinity", "POST", "/update/gauge/temperature/-Inf", 400, storageSpy{}},
		{"неправильный запрос 6", "POST", "/update/counter/PollCount/1.5", 400, storageSpy{}},
		{"неправильный запрос 7", "POST", "/update/gauge/temperature/", 400, storageSpy{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spy := &storageSpy{}

			handler := NewHandler(service.NewMetrics(spy), nil)
			router := chi.NewRouter()
			router.Post("/update/*", handler.UpdateHandler)

			request := httptest.NewRequest(tt.method, tt.path, nil)
			request.Header.Set("Content-Type", "text/plain")

			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			assert.Equal(t, tt.code, response.Code)
			assert.Equal(t, tt.wantStorage, *spy)
		})
	}
}

func TestUpdatesHandlerForwardsReportID(t *testing.T) {
	for _, tt := range []struct {
		name     string
		reportID string
	}{
		{name: "with key", reportID: "report-a"},
		{name: "without key"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			spy := &storageSpy{}
			handler := NewHandler(service.NewMetrics(spy), nil)
			body := strings.NewReader(`[{"id":"PollCount","type":"counter","delta":5}]`)
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/updates/", body)
			req.Header.Set("Content-Type", "application/json")
			if tt.reportID != "" {
				req.Header.Set("Idempotency-Key", tt.reportID)
			}
			resp := httptest.NewRecorder()

			handler.UpdatesHandler(resp, req)

			delta := int64(5)
			assert.Equal(t, http.StatusOK, resp.Code)
			assert.Equal(t, 1, spy.batchCalls)
			assert.Equal(t, tt.reportID, spy.reportID)
			assert.Equal(t, []models.Metrics{{ID: "PollCount", MType: models.Counter, Delta: &delta}}, spy.batch)
		})
	}
}
