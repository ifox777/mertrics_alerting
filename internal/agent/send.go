package agent

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"syscall"
	"time"

	models "github.com/ifox777/metrics-alerting/internal/model"
	"github.com/ifox777/metrics-alerting/internal/signature"
)

func SendGauge(ctx context.Context, address, name, key string, gauge float64) error {
	return sendMetric(ctx, address, key, models.Metrics{
		ID:    name,
		MType: models.Gauge,
		Value: &gauge,
	})
}

func SendCounter(ctx context.Context, address, name, key string, delta int64) error {
	return sendMetric(ctx, address, key, models.Metrics{
		ID:    name,
		MType: models.Counter,
		Delta: &delta,
	})
}

func SendBatch(ctx context.Context, address, reportID, key string, batch []models.Metrics) error {
	if len(batch) == 0 {
		return nil
	}

	if err := sendJSON(ctx, address, "/updates/", reportID, batch, key); err != nil {
		return fmt.Errorf("send metrics batch to %s: %w", address, err)
	}
	return nil
}

func SendLegacyBatch(ctx context.Context, address, key string, batch []models.Metrics) error {
	if len(batch) == 0 {
		return nil
	}

	for i := 0; i < len(batch); i++ {
		if err := sendMetric(ctx, address, key, batch[i]); err != nil {
			return fmt.Errorf("send metrics to %s: %w", address, err)
		}
	}
	return nil
}

func sendMetric(ctx context.Context, address, key string, metric models.Metrics) error {
	if err := sendJSON(ctx, address, "/update", "", metric, key); err != nil {
		return fmt.Errorf("send %s %s to %s: %w", metric.MType, metric.ID, address, err)
	}
	return nil
}

func sendJSON(ctx context.Context, address, path, reportID string, payload any, key string) error {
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
		err := postJSON(ctx, endpoint, reportID, key, body.Bytes())
		if !isRetryableConnectionError(err) || attempt == len(retryDelays) {
			return err
		}
		timer := time.NewTimer(retryDelays[attempt])
		select {
		case <-timer.C:
			// Пауза закончилась. Цикл идет к след. попытке
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

func postJSON(ctx context.Context, endpoint, reportID, key string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	if key != "" {
		hash := signature.Sign(body, key)
		req.Header.Set("HashSHA256", hash)
	}

	if reportID != "" {
		req.Header.Set("Idempotency-Key", reportID)
		req.GetBody = nil
	}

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
