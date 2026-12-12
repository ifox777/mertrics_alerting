package agent

import (
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	models "github.com/ifox777/metrics-alerting/internal/model"
	"github.com/stretchr/testify/require"
)

func TestSendBatchRetry(t *testing.T) {
	allAttempts := []time.Duration{0, time.Second, 4 * time.Second, 9 * time.Second}
	for _, tt := range []struct {
		name        string
		failedDials int
		writeError  bool
		status      int
		wantTimes   []time.Duration
		wantError   bool
	}{
		{name: "eventual success", failedDials: 3, status: http.StatusOK, wantTimes: allAttempts},
		{name: "attempt limit", failedDials: 4, wantTimes: allAttempts, wantError: true},
		{name: "write error", writeError: true, wantTimes: []time.Duration{0}, wantError: true},
		{name: "HTTP error", status: http.StatusInternalServerError, wantTimes: []time.Duration{0}, wantError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				var times []time.Duration
				var firstBody []byte
				previousClient := http.DefaultClient
				defer func() { http.DefaultClient = previousClient }()

				http.DefaultClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					times = append(times, time.Since(start))
					require.Equal(t, "/updates/", r.URL.Path)
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					require.NotEmpty(t, body)
					require.NoError(t, r.Body.Close())
					if firstBody == nil {
						firstBody = body
					}
					require.Equal(t, firstBody, body)

					if len(times) <= tt.failedDials {
						return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
					}
					if tt.writeError {
						return nil, &net.OpError{Op: "write", Net: "tcp", Err: syscall.ECONNRESET}
					}
					return &http.Response{StatusCode: tt.status, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
				})}

				delta := int64(2)
				err := SendBatch("metrics.test:8080", []models.Metrics{{ID: "PollCount", MType: models.Counter, Delta: &delta}})
				if tt.wantError {
					require.Error(t, err)
				} else {
					require.NoError(t, err)
				}
				require.Equal(t, tt.wantTimes, times)
			})
		})
	}
}
