package middleware

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/ifox777/metrics-alerting/internal/signature"
	"github.com/stretchr/testify/require"
)

func TestVerifyRequest(t *testing.T) {
	const key = "test-key"
	const body = "metric data"
	validHash := signature.Sign([]byte(body), key)

	tests := []struct {
		name       string
		key        string
		body       string
		hash       string
		readError  bool
		wantStatus int
	}{
		{name: "valid", key: key, body: body, hash: validHash, wantStatus: http.StatusOK},
		{name: "wrong key", key: key, body: body, hash: signature.Sign([]byte(body), "other"), wantStatus: http.StatusBadRequest},
		{name: "modified body", key: key, body: "changed", hash: validHash, wantStatus: http.StatusBadRequest},
		{name: "missing hash", key: key, body: body, wantStatus: http.StatusBadRequest},
		{name: "malformed hash", key: key, body: body, hash: "invalid", wantStatus: http.StatusBadRequest},
		{name: "empty body", key: key, hash: signature.Sign(nil, key), wantStatus: http.StatusOK},
		{name: "read error", key: key, hash: validHash, readError: true, wantStatus: http.StatusBadRequest},
		{name: "disabled", body: body, wantStatus: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			if tt.hash != "" {
				request.Header.Set("HashSHA256", tt.hash)
			}
			if tt.readError {
				request.Body = io.NopCloser(iotest.ErrReader(errors.New("read failed")))
			}
			response := httptest.NewRecorder()
			calls := 0
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				got, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Equal(t, tt.body, string(got))
				w.WriteHeader(http.StatusOK)
			})

			VerifyRequest(tt.key)(next).ServeHTTP(response, request)

			require.Equal(t, tt.wantStatus, response.Code)
			if tt.wantStatus == http.StatusOK {
				require.Equal(t, 1, calls)
			} else {
				require.Zero(t, calls)
				require.Equal(t, "application/json", response.Header().Get("Content-Type"))
			}
		})
	}
}

func TestSignResponse(t *testing.T) {
	const key = "test-key"
	tests := []struct {
		name       string
		key        string
		status     int
		writes     []string
		wantStatus int
		wantBody   string
	}{
		{name: "implicit success", key: key, writes: []string{"Hello", "World"}, wantStatus: http.StatusOK, wantBody: "HelloWorld"},
		{name: "explicit error", key: key, status: http.StatusBadRequest, writes: []string{"bad", " input"}, wantStatus: http.StatusBadRequest, wantBody: "bad input"},
		{name: "no writes", key: key, wantStatus: http.StatusOK},
		{name: "empty explicit status", key: key, status: http.StatusCreated, wantStatus: http.StatusCreated},
		{name: "disabled", writes: []string{"body"}, wantStatus: http.StatusOK, wantBody: "body"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Content-Type", "text/plain")
				w.Header().Add("Set-Cookie", "one=1")
				w.Header().Add("Set-Cookie", "two=2")
				if tt.status != 0 {
					w.WriteHeader(tt.status)
				}
				for _, data := range tt.writes {
					n, err := w.Write([]byte(data))
					require.NoError(t, err)
					require.Equal(t, len(data), n)
				}
			})
			response := httptest.NewRecorder()
			SignResponse(tt.key)(next).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))

			require.Equal(t, 1, calls)
			require.Equal(t, tt.wantStatus, response.Code)
			require.Equal(t, tt.wantBody, response.Body.String())
			require.Equal(t, "text/plain", response.Header().Get("Content-Type"))
			require.Equal(t, []string{"one=1", "two=2"}, response.Header().Values("Set-Cookie"))
			if tt.key == "" {
				require.Empty(t, response.Header().Values("HashSHA256"))
			} else {
				require.Equal(t, signature.Sign([]byte(tt.wantBody), tt.key), response.Header().Get("HashSHA256"))
			}
		})
	}
}

type failingResponseWriter struct {
	header     http.Header
	statuses   []int
	writeCount int
}

func (w *failingResponseWriter) Header() http.Header { return w.header }

func (w *failingResponseWriter) WriteHeader(status int) {
	w.statuses = append(w.statuses, status)
}

func (w *failingResponseWriter) Write([]byte) (int, error) {
	w.writeCount++
	return 0, errors.New("connection closed")
}

func TestSignResponseWriteError(t *testing.T) {
	const key = "test-key"
	writer := &failingResponseWriter{header: make(http.Header)}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write([]byte("body"))
		require.NoError(t, err)
	})
	SignResponse(key)(next).ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/", nil))
	require.Equal(t, []int{http.StatusOK}, writer.statuses)
	require.Equal(t, 1, writer.writeCount)
	require.Equal(t, signature.Sign([]byte("body"), key), writer.header.Get("HashSHA256"))
}
