package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ifox777/metrics-alerting/internal/handler"
	"github.com/ifox777/metrics-alerting/internal/repository"
	"github.com/ifox777/metrics-alerting/internal/service"
	"github.com/ifox777/metrics-alerting/internal/signature"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestSignedMetrics(t *testing.T) {
	const key = "test-key"
	metrics := service.NewMetrics(repository.NewMemStorage())
	router := newRouter(handler.NewHandler(metrics, nil), zap.NewNop(), key)

	send := func(method, path, reportID, signKey, payload string, gzipBody, acceptGzip bool) *httptest.ResponseRecorder {
		t.Helper()
		body := []byte(payload)
		if gzipBody {
			var compressed bytes.Buffer
			writer := gzip.NewWriter(&compressed)
			_, err := writer.Write(body)
			require.NoError(t, err)
			require.NoError(t, writer.Close())
			body = compressed.Bytes()
		}
		request := httptest.NewRequest(method, path, bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Idempotency-Key", reportID)
		if gzipBody {
			request.Header.Set("Content-Encoding", "gzip")
		}
		if acceptGzip {
			request.Header.Set("Accept-Encoding", "gzip")
		}
		if signKey != "" {
			request.Header.Set("HashSHA256", signature.Sign(body, signKey))
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, signature.Sign(response.Body.Bytes(), key), response.Header().Get("HashSHA256"))
		return response
	}

	valid := send(http.MethodPost, "/updates/", "valid", key, `[{"id":"PollCount","type":"counter","delta":3}]`, true, false)
	require.Equal(t, http.StatusOK, valid.Code)
	require.Empty(t, valid.Body.Bytes())

	wrong := send(http.MethodPost, "/updates/", "wrong", "wrong-key", `[{"id":"PollCount","type":"counter","delta":100}]`, true, true)
	require.Equal(t, http.StatusBadRequest, wrong.Code)
	missing := send(http.MethodPost, "/updates/", "missing", "", `[{"id":"PollCount","type":"counter","delta":100}]`, false, false)
	require.Equal(t, http.StatusBadRequest, missing.Code)

	value, err := metrics.Value(t.Context(), "counter", "PollCount")
	require.NoError(t, err)
	require.Equal(t, "3", value)

	plain := send(http.MethodGet, "/value/counter/PollCount", "", key, "", false, false)
	require.Equal(t, http.StatusOK, plain.Code)
	require.Equal(t, "3", plain.Body.String())

	compressed := send(http.MethodPost, "/value/", "", key, `{"id":"PollCount","type":"counter"}`, false, true)
	require.Equal(t, http.StatusOK, compressed.Code)
	require.Equal(t, "gzip", compressed.Header().Get("Content-Encoding"))
	reader, err := gzip.NewReader(bytes.NewReader(compressed.Body.Bytes()))
	require.NoError(t, err)
	decoded, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	require.JSONEq(t, `{"id":"PollCount","type":"counter","delta":3}`, string(decoded))

	unsignedRouter := newRouter(handler.NewHandler(metrics, nil), zap.NewNop(), "")
	response := httptest.NewRecorder()
	unsignedRouter.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/value/counter/PollCount", nil))
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "3", response.Body.String())
	require.Empty(t, response.Header().Values("HashSHA256"))
}
