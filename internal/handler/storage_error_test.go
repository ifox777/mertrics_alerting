package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	models "github.com/ifox777/metrics-alerting/internal/model"
	"github.com/stretchr/testify/require"
)

type failingMetricsService struct {
	err error
}

func (s failingMetricsService) Update(context.Context, string, string, string) error {
	return s.err
}

func (s failingMetricsService) AddCounter(context.Context, string, int64) (int64, error) {
	return 0, s.err
}

func (s failingMetricsService) UpdateBatch(context.Context, string, []models.Metrics) error {
	return s.err
}

func (s failingMetricsService) Value(context.Context, string, string) (string, error) {
	return "", s.err
}

func (s failingMetricsService) GetAll(context.Context) (map[string]float64, map[string]int64, error) {
	return nil, nil, s.err
}

func TestMetricHandlersReturnInternalServerError(t *testing.T) {
	failure := errors.New("storage connection lost")
	h := NewHandler(failingMetricsService{err: failure}, nil)
	router := chi.NewRouter()
	router.Post("/update/*", h.UpdateHandler)
	router.Post("/update/", h.UpdateJSONHandler)
	router.Post("/updates/", h.UpdatesHandler)
	router.Get("/value/{type}/{name}", h.ValueHandler)
	router.Post("/value/", h.ValueJSONHandler)
	router.Get("/", h.ListHandler)

	for _, tt := range []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodPost, path: "/update/gauge/Alloc/10"},
		{method: http.MethodPost, path: "/update/", body: `{"id":"Alloc","type":"gauge","value":10}`},
		{method: http.MethodPost, path: "/update/", body: `{"id":"PollCount","type":"counter","delta":5}`},
		{method: http.MethodPost, path: "/updates/", body: `[{"id":"Alloc","type":"gauge","value":10}]`},
		{method: http.MethodGet, path: "/value/gauge/Alloc"},
		{method: http.MethodPost, path: "/value/", body: `{"id":"Alloc","type":"gauge"}`},
		{method: http.MethodGet, path: "/"},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			resp := httptest.NewRecorder()

			router.ServeHTTP(resp, req)

			require.Equal(t, http.StatusInternalServerError, resp.Code)
			require.NotContains(t, resp.Body.String(), failure.Error())
		})
	}
}
