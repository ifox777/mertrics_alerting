package agent

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	models "github.com/ifox777/metrics-alerting/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSendGauge(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		wantErr bool
		key     string
	}{
		{"success", 200, false, ""},
		{"signed success", 200, false, "test-key"},
		{"request error", 400, true, "test-key"},
		{"response error", 500, true, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					checkMetricRequest(t, r, "/update", `{"id":"Alloc","type":"gauge","value":21.5}`, tt.key)
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tt.status)
				}))

			defer server.Close()
			address := strings.TrimPrefix(server.URL, "http://")
			err := SendGauge(t.Context(), address, "Alloc", tt.key, 21.5)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "send gauge Alloc to "+address)
				assert.Contains(t, err.Error(), "HTTP status "+strconv.Itoa(tt.status))
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestSendCounter(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		wantErr bool
		key     string
	}{
		{"success", 200, false, ""},
		{"signed success", 200, false, "test-key"},
		{"request error", 400, true, "test-key"},
		{"response error", 500, true, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					checkMetricRequest(t, r, "/update", `{"id":"Alloc","type":"counter","delta":2}`, tt.key)
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tt.status)
				}))
			defer server.Close()
			address := strings.TrimPrefix(server.URL, "http://")
			err := SendCounter(t.Context(), address, "Alloc", tt.key, 2)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "send counter Alloc to "+address)
				assert.Contains(t, err.Error(), "HTTP status "+strconv.Itoa(tt.status))
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestSendBatch(t *testing.T) {
	var gauge float64
	delta := int64(5)
	batch := []models.Metrics{
		{ID: "Alloc", MType: models.Gauge, Value: &gauge},
		{ID: "PollCount", MType: models.Counter, Delta: &delta},
	}
	const wantJSON = `[{"id":"Alloc","type":"gauge","value":0},{"id":"PollCount","type":"counter","delta":5}]`
	tests := []struct {
		name   string
		status int
		key    string
	}{
		{name: "accepted", status: http.StatusOK},
		{name: "signed batch accepted", status: http.StatusOK, key: "test-key"},
		{name: "server error", status: http.StatusInternalServerError, key: "test-key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				checkMetricRequest(t, r, "/updates/", wantJSON, tt.key)
				assert.Equal(t, "report-a", r.Header.Get("Idempotency-Key"))
				w.WriteHeader(tt.status)
			}))
			defer server.Close()

			address := strings.TrimPrefix(server.URL, "http://")
			err := SendBatch(t.Context(), address, "report-a", tt.key, batch)
			require.EqualValues(t, 1, requests.Load())
			if tt.status == http.StatusOK {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "HTTP status 500")
			}
		})
	}
}

func TestSendBatchSkipsEmptyBatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("empty batch triggered an HTTP request")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()

	address := strings.TrimPrefix(server.URL, "http://")
	require.NoError(t, SendBatch(t.Context(), address, "report-a", "", nil))
	require.NoError(t, SendBatch(t.Context(), address, "report-a", "test-key", []models.Metrics{}))
}

func TestSendLegacyBatch(t *testing.T) {
	value, delta := 21.5, int64(5)
	batch := []models.Metrics{
		{ID: "Alloc", MType: models.Gauge, Value: &value},
		{ID: "PollCount", MType: models.Counter, Delta: &delta},
	}
	const gaugeJSON = `{"id":"Alloc","type":"gauge","value":21.5}`
	const counterJSON = `{"id":"PollCount","type":"counter","delta":5}`

	for _, tt := range []struct {
		name       string
		batch      []models.Metrics
		wantBodies []string
		status     int
		key        string
	}{
		{name: "both metrics in order", batch: batch, wantBodies: []string{gaugeJSON, counterJSON}, status: http.StatusOK},
		{name: "both signed metrics in order", batch: batch, wantBodies: []string{gaugeJSON, counterJSON}, status: http.StatusOK, key: "test-key"},
		{name: "one counter", batch: batch[1:], wantBodies: []string{counterJSON}, status: http.StatusOK},
		{name: "stop on first error", batch: batch, wantBodies: []string{gaugeJSON}, status: http.StatusInternalServerError},
		{name: "empty batch", status: http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32
			mux := http.NewServeMux()
			mux.HandleFunc("POST /update", func(w http.ResponseWriter, r *http.Request) {
				index := int(requests.Add(1)) - 1
				assert.Empty(t, r.Header.Values("Idempotency-Key"))
				if assert.Less(t, index, len(tt.wantBodies), "unexpected legacy request") {
					checkMetricRequest(t, r, "/update", tt.wantBodies[index], tt.key)
				}
				w.WriteHeader(tt.status)
			})
			server := httptest.NewServer(mux)
			defer server.Close()

			address := strings.TrimPrefix(server.URL, "http://")
			err := SendLegacyBatch(t.Context(), address, tt.key, tt.batch)
			require.EqualValues(t, len(tt.wantBodies), requests.Load())
			if tt.status == http.StatusOK {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "HTTP status 500")
			}
		})
	}
}

func TestSendGaugeNetworkError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		},
	))

	address := strings.TrimPrefix(server.URL, "http://")
	server.Close()

	err := SendGauge(t.Context(), address, "Alloc", "", 21.5)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "send gauge Alloc to "+address+": ")
	var requestErr *url.Error
	require.ErrorAs(t, err, &requestErr)
}

func TestSendCounterNetworkError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		},
	))

	address := strings.TrimPrefix(server.URL, "http://")
	server.Close()

	err := SendCounter(t.Context(), address, "Alloc", "", 2)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "send counter Alloc to "+address+": ")
	var requestErr *url.Error
	require.ErrorAs(t, err, &requestErr)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type trackedResponseBody struct {
	io.Reader
	closeCalls int
}

func (b *trackedResponseBody) Close() error {
	b.closeCalls++
	return nil
}

func TestSendClosesResponseBody(t *testing.T) {
	senders := []struct {
		name string
		send func(context.Context, string) error
	}{
		{"gauge", func(ctx context.Context, address string) error { return SendGauge(ctx, address, "Alloc", "", 21.5) }},
		{"counter", func(ctx context.Context, address string) error { return SendCounter(ctx, address, "PollCount", "", 2) }},
	}

	for _, sender := range senders {
		t.Run(sender.name, func(t *testing.T) {
			for _, status := range []int{http.StatusOK, http.StatusBadRequest, http.StatusInternalServerError} {
				t.Run(strconv.Itoa(status), func(t *testing.T) {
					body := &trackedResponseBody{Reader: strings.NewReader("response")}
					previousClient := http.DefaultClient
					t.Cleanup(func() { http.DefaultClient = previousClient })
					// Replace the default HTTP client for this serial test.
					http.DefaultClient = &http.Client{
						Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
							return &http.Response{
								StatusCode:    status,
								Header:        make(http.Header),
								Body:          body,
								ContentLength: int64(len("response")),
								Request:       req,
							}, nil
						}),
					}

					err := sender.send(t.Context(), "metrics.test:8080")
					// Check cleanup before a fatal assertion can stop the test.
					assert.Equal(t, 1, body.closeCalls, "response body must be closed once before returning")
					if status == http.StatusOK {
						require.NoError(t, err)
					} else {
						require.Error(t, err)
					}
				})
			}
		})
	}
}

func checkMetricRequest(t *testing.T, r *http.Request, wantPath, wantJSON, key string) {
	t.Helper()

	assert.Equal(t, http.MethodPost, r.Method)
	assert.Equal(t, wantPath, r.URL.Path)
	assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
	assert.Equal(t, "gzip", r.Header.Get("Content-Encoding"))

	rawBody, err := io.ReadAll(r.Body)
	if !assert.NoError(t, err) {
		return
	}
	checkRequestSignature(t, r, rawBody, key)

	reader, err := gzip.NewReader(bytes.NewReader(rawBody))
	if !assert.NoError(t, err) {
		return
	}
	defer reader.Close()

	body, err := io.ReadAll(reader)
	if assert.NoError(t, err) {
		assert.JSONEq(t, wantJSON, string(body))
	}
}

func checkRequestSignature(t *testing.T, r *http.Request, body []byte, key string) {
	t.Helper()
	if key == "" {
		assert.Empty(t, r.Header.Values("HashSHA256"))
		return
	}
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write(body)
	assert.Equal(t, []string{hex.EncodeToString(mac.Sum(nil))}, r.Header.Values("HashSHA256"))
}
