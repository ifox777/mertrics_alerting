package agent

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"syscall"
	"time"

	models "github.com/ifox777/metrics-alerting/internal/model"
)

func SendGauge(address, name string, gauge float64) error {
	return sendMetric(address, models.Metrics{
		ID:    name,
		MType: models.Gauge,
		Value: &gauge,
	})
}

func SendCounter(address, name string, delta int64) error {
	return sendMetric(address, models.Metrics{
		ID:    name,
		MType: models.Counter,
		Delta: &delta,
	})
}

func SendBatch(address string, batch []models.Metrics) error {
	if len(batch) == 0 {
		return nil
	}

	if err := sendJSON(address, "/updates/", batch); err != nil {
		return fmt.Errorf("send metrics batch to %s: %w", address, err)
	}
	return nil
}

func sendMetric(address string, metric models.Metrics) error {
	if err := sendJSON(address, "/update", metric); err != nil {
		return fmt.Errorf("send %s %s to %s: %w", metric.MType, metric.ID, address, err)
	}
	return nil
}

func sendJSON(address, path string, payload any) error {
	var body bytes.Buffer
	gz := gzip.NewWriter(&body)

	if err := json.NewEncoder(gz).Encode(payload); err != nil {
		return fmt.Errorf("encode JSON: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("finish gzip: %w", err)
	}

	endpoint, err := url.JoinPath("http://"+address, path)
	if err != nil {
		return fmt.Errorf("build URL: %w", err)
	}

	retryDelays := [...]time.Duration{time.Second, 3 * time.Second, 5 * time.Second}
	for attempt := 0; ; attempt++ {
		err := postJSON(endpoint, body.Bytes())
		if !isRetryableConnectionError(err) || attempt == len(retryDelays) {
			return err
		}
		time.Sleep(retryDelays[attempt])
	}
}

func postJSON(endpoint string, body []byte) error {
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}
	return nil
}

func isRetryableConnectionError(err error) bool {
	var opErr *net.OpError
	if !errors.As(err, &opErr) || opErr.Op != "dial" {
		return false
	}

	return opErr.Timeout() ||
		errors.Is(opErr, syscall.ECONNREFUSED) ||
		errors.Is(opErr, syscall.ECONNRESET) ||
		errors.Is(opErr, syscall.ENETUNREACH) ||
		errors.Is(opErr, syscall.EHOSTUNREACH)
}
