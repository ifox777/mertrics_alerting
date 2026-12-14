package main

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestServerFileAndMemoryStorage(t *testing.T) {
	for _, tt := range []struct {
		name        string
		useFile     bool
		interval    string
		wantRestore bool
	}{
		{name: "memory", interval: "300"},
		{name: "sync file", useFile: true, interval: "0", wantRestore: true},
		{name: "periodic file", useFile: true, interval: "1", wantRestore: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := ""
			if tt.useFile {
				path = filepath.Join(t.TempDir(), "metrics.json")
			}
			env := []string{"FILE_STORAGE_PATH=" + path, "STORE_INTERVAL=" + tt.interval, "RESTORE=true"}
			process, baseURL := runStorageServer(t, env...)
			requestStorage(t, http.MethodPost, baseURL+"/update/counter/PollCount/15", http.StatusOK)
			if tt.useFile {
				switch tt.interval {
				case "0":
					require.FileExists(t, path)
				case "1":
					require.Eventually(t, func() bool {
						_, err := os.Stat(path)
						return err == nil
					}, 5*time.Second, 20*time.Millisecond)
				}
			}
			stopStorageServer(t, process)

			process, baseURL = runStorageServer(t, env...)
			if tt.wantRestore {
				value := requestStorage(t, http.MethodGet, baseURL+"/value/counter/PollCount", http.StatusOK)
				require.Equal(t, "15", value)
			} else {
				requestStorage(t, http.MethodGet, baseURL+"/value/counter/PollCount", http.StatusNotFound)
			}
			stopStorageServer(t, process)
		})
	}
}

func TestServerPostgresTakesPriorityAndRestoresMetrics(t *testing.T) {
	dsn := storageTestDSN(t)
	path := filepath.Join(t.TempDir(), "metrics.json")
	const originalFile = "invalid JSON"
	require.NoError(t, os.WriteFile(path, []byte(originalFile), 0600))
	env := []string{"DATABASE_DSN=" + dsn, "FILE_STORAGE_PATH=" + path, "STORE_INTERVAL=1", "RESTORE=true"}

	process, baseURL := runStorageServer(t, env...)
	requestStorage(t, http.MethodPost, baseURL+"/update/counter/PollCount/10", http.StatusOK)
	requestStorage(t, http.MethodPost, baseURL+"/update/counter/PollCount/5", http.StatusOK)
	select {
	case <-process.done:
		t.Fatalf("server exited during the file storage interval: %v\n%s", process.waitErr, process.output.String())
	case <-time.After(1500 * time.Millisecond):
	}
	stopStorageServer(t, process)

	process, baseURL = runStorageServer(t, env...)
	value := requestStorage(t, http.MethodGet, baseURL+"/value/counter/PollCount", http.StatusOK)
	require.Equal(t, "15", value)
	stopStorageServer(t, process)

	file, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, originalFile, string(file))
}

func TestServerSyncFileBatchUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metrics.json")
	env := []string{"FILE_STORAGE_PATH=" + path, "STORE_INTERVAL=0", "RESTORE=true"}

	process, baseURL := runStorageServer(t, env...)
	postMetricsBatch(t, baseURL, validMetricsBatch, http.StatusOK)
	require.FileExists(t, path)

	client := &http.Client{Timeout: 2 * time.Second}
	defer client.CloseIdleConnections()
	update := strings.NewReader(`{"id":"PollCount","type":"counter","delta":3}`)
	resp, err := client.Post(baseURL+"/update/", "application/json", update)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.JSONEq(t, `{"id":"PollCount","type":"counter","delta":18}`, string(body))

	stopStorageServer(t, process)

	process, baseURL = runStorageServer(t, env...)
	counter := requestStorage(t, http.MethodGet, baseURL+"/value/counter/PollCount", http.StatusOK)
	require.Equal(t, "18", counter)
	stopStorageServer(t, process)
}

func TestServerSyncFileRejectsUpdateWhenSnapshotFails(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	path := filepath.Join(dir, "metrics.json")
	process, baseURL := runStorageServer(t, "FILE_STORAGE_PATH="+path, "STORE_INTERVAL=0", "RESTORE=false")
	const batch = `[{"id":"PollCount","type":"counter","delta":5}]`

	postMetricsBatch(t, baseURL, batch, http.StatusInternalServerError)
	requestStorage(t, http.MethodPost, baseURL+"/update/counter/PollCount/5", http.StatusInternalServerError)
	requestStorage(t, http.MethodGet, baseURL+"/value/counter/PollCount", http.StatusNotFound)

	require.NoError(t, os.Mkdir(dir, 0700))
	postMetricsBatch(t, baseURL, batch, http.StatusOK)
	counter := requestStorage(t, http.MethodGet, baseURL+"/value/counter/PollCount", http.StatusOK)
	require.Equal(t, "5", counter)
	stopStorageServer(t, process)

	process, baseURL = runStorageServer(t, "FILE_STORAGE_PATH="+path, "STORE_INTERVAL=0", "RESTORE=true")
	counter = requestStorage(t, http.MethodGet, baseURL+"/value/counter/PollCount", http.StatusOK)
	require.Equal(t, "5", counter)
	stopStorageServer(t, process)
}

func TestServerPostgresBatchUpdate(t *testing.T) {
	process, baseURL := runStorageServer(t, "DATABASE_DSN="+storageTestDSN(t), "FILE_STORAGE_PATH=")
	postMetricsBatch(t, baseURL, validMetricsBatch, http.StatusOK)

	gauge := requestStorage(t, http.MethodGet, baseURL+"/value/gauge/Alloc", http.StatusOK)
	require.Equal(t, "0", gauge)
	counter := requestStorage(t, http.MethodGet, baseURL+"/value/counter/PollCount", http.StatusOK)
	require.Equal(t, "15", counter)

	requestStorage(t, http.MethodPost, baseURL+"/update/counter/limit/9223372036854775807", http.StatusOK)
	postMetricsBatch(t, baseURL, `[
		{"id":"Rollback","type":"gauge","value":10},
		{"id":"limit","type":"counter","delta":1}
	]`, http.StatusInternalServerError)
	requestStorage(t, http.MethodGet, baseURL+"/value/gauge/Rollback", http.StatusNotFound)
	counter = requestStorage(t, http.MethodGet, baseURL+"/value/counter/limit", http.StatusOK)
	require.Equal(t, "9223372036854775807", counter)
	stopStorageServer(t, process)
}

func runStorageServer(t *testing.T, env ...string) (*serverProcess, string) {
	t.Helper()
	address := unusedServerAddress(t)
	process := startServerProcess(t, address, env...)
	waitForServer(t, process, address)
	return process, "http://" + address
}

func stopStorageServer(t *testing.T, process *serverProcess) {
	t.Helper()
	require.NoError(t, process.cmd.Process.Signal(syscall.SIGTERM))
	process.wait(t)
	require.NoError(t, process.waitErr, process.output.String())
}

func requestStorage(t *testing.T, method, target string, wantStatus int) string {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), method, target, nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, wantStatus, resp.StatusCode, "%s %s: %s", method, target, body)
	return string(body)
}

func storageTestDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_DSN to run PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := conn.Close(ctx); err != nil {
			t.Errorf("close PostgreSQL connection: %v", err)
		}
	})
	schema := "metrics_test_" + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{schema}.Sanitize()
	_, err = conn.Exec(ctx, "CREATE SCHEMA "+quoted)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		address, err := url.Parse(dsn)
		require.NoError(t, err)
		query := address.Query()
		query.Set("search_path", schema)
		address.RawQuery = query.Encode()
		return address.String()
	}
	return dsn + " search_path=" + schema
}
