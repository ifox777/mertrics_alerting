package agent

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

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

	req, err := http.NewRequest(http.MethodPost, endpoint, &body)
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
