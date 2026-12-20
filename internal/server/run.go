package server

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ifox777/metrics-alerting/internal/config"
	"github.com/ifox777/metrics-alerting/internal/handler"
	models "github.com/ifox777/metrics-alerting/internal/model"
	"github.com/ifox777/metrics-alerting/internal/repository"
	"github.com/ifox777/metrics-alerting/internal/service"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

type syncMetrics struct {
	*service.Metrics
	store *repository.MemStorage
	path  string
}

func (s *syncMetrics) Update(ctx context.Context, kind, name, raw string) error {
	return s.store.UpdateAndSave(s.path, func(next *repository.MemStorage) error {
		return service.NewMetrics(next).Update(ctx, kind, name, raw)
	})
}

func (s *syncMetrics) AddCounter(ctx context.Context, name string, delta int64) (int64, error) {
	var total int64
	err := s.store.UpdateAndSave(s.path, func(next *repository.MemStorage) error {
		var err error
		total, err = service.NewMetrics(next).AddCounter(ctx, name, delta)
		return err
	})
	if err != nil {
		return 0, err
	}
	return total, nil
}

func Run(cfg config.ServerConfig) error {
	var server http.Server
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()
	logConfig := zap.NewProductionConfig()
	logConfig.Sampling = nil

	logger, err := logConfig.Build()
	if err != nil {
		return fmt.Errorf("create HTTP logger: %w", err)
	}
	defer func() { _ = logger.Sync() }()
	var db *pgxpool.Pool
	if cfg.DatabaseDSN != "" {
		db, err = pgxpool.New(ctx, cfg.DatabaseDSN)
		if err != nil {
			return fmt.Errorf("create database connection: %w", err)
		}
		defer db.Close()
		err = repository.Migrate(ctx, db)
		if err != nil {
			return fmt.Errorf("migration attempt: %w", err)
		}
	}

	useFile := db == nil && cfg.FileStoragePath != ""

	var storage *repository.MemStorage
	var metricsStorage service.Storage

	if db != nil {
		metricsStorage = repository.NewPostgresStorage(db)
	} else {
		storage = repository.NewMemStorage()
		metricsStorage = storage
	}

	if useFile && cfg.Restore {
		if err := storage.LoadFromFile(cfg.FileStoragePath); err != nil {
			return fmt.Errorf("restore metrics from %q: %w", cfg.FileStoragePath, err)
		}
	}
	metrics := service.NewMetrics(metricsStorage)
	var api handler.MetricsService = metrics
	if useFile && cfg.StoreInterval == 0 {
		api = &syncMetrics{
			Metrics: metrics,
			store:   storage,
			path:    cfg.FileStoragePath,
		}
	}

	metricsHandler := handler.NewHandler(api, db)

	server.Addr = cfg.Address
	server.Handler = newRouter(metricsHandler, logger, cfg.Key)

	serverErr := make(chan error, 1)

	go func() {
		err := server.ListenAndServe()
		if err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
	}()

	var ticks <-chan time.Time
	if useFile && cfg.StoreInterval > 0 {
		ticker := time.NewTicker(cfg.StoreInterval)
		defer ticker.Stop()
		ticks = ticker.C
	}

	for {
		select {
		case <-ticks:
			if err := storage.SaveToFile(cfg.FileStoragePath); err != nil {
				log.Printf("save metrics: %v", err)
			}

		case err := <-serverErr:
			return err

		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			if err := server.Shutdown(shutdownCtx); err != nil {
				return err
			}
			if useFile && cfg.StoreInterval > 0 {
				return storage.SaveToFile(cfg.FileStoragePath)
			}
			return nil
		}
	}
}

func (s *syncMetrics) UpdateBatch(ctx context.Context, reportID string, batch []models.Metrics) error {
	if len(batch) == 0 {
		return nil
	}

	return s.store.UpdateAndSave(s.path, func(storage *repository.MemStorage) error {
		return service.NewMetrics(storage).UpdateBatch(ctx, reportID, batch)
	})
}
