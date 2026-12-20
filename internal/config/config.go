package config

import (
	"flag"
	"fmt"
	"math"
	"os"
	"strconv"
	"time"
)

type ServerConfig struct {
	Address         string
	StoreInterval   time.Duration
	FileStoragePath string
	Restore         bool
	DatabaseDSN     string
	Key             string
}

type AgentConfig struct {
	Address        string
	ReportInterval time.Duration
	PollInterval   time.Duration
	LegacyUpdates  bool
	Key            string
	RateLimit      int
}

func ParseServer(args []string) (ServerConfig, error) {
	fs := flag.NewFlagSet("flag", flag.ContinueOnError)
	address := fs.String("a", "localhost:8080", "server address")
	interval := fs.String("i", "300", "store interval in seconds")
	filePath := fs.String("f", "", "metrics storage file")
	databaseDSN := fs.String("d", "", "database destination")
	key := fs.String("k", "", "key")
	restore := fs.Bool("r", true, "restore metrics from file on startup")

	if err := fs.Parse(args); err != nil {
		return ServerConfig{}, err
	}

	rawInterval := *interval
	if value, ok := os.LookupEnv("STORE_INTERVAL"); ok {
		rawInterval = value
	}

	seconds, err := strconv.ParseInt(rawInterval, 10, 64)
	if err != nil {
		return ServerConfig{}, fmt.Errorf("parse store interval %q: %w", rawInterval, err)
	}
	const maxSeconds = math.MaxInt64 / int64(time.Second)
	if seconds < 0 || seconds > maxSeconds {
		return ServerConfig{}, fmt.Errorf("store interval must be between 0 and %d seconds", maxSeconds)
	}

	cfg := ServerConfig{
		Address:         *address,
		StoreInterval:   time.Duration(seconds) * time.Second,
		FileStoragePath: *filePath,
		Restore:         *restore,
		DatabaseDSN:     *databaseDSN,
		Key:             *key,
	}
	if value, ok := os.LookupEnv("ADDRESS"); ok {
		cfg.Address = value
	}
	if value, ok := os.LookupEnv("FILE_STORAGE_PATH"); ok {
		cfg.FileStoragePath = value
	}
	if value, ok := os.LookupEnv("DATABASE_DSN"); ok {
		cfg.DatabaseDSN = value
	}
	if value, ok := os.LookupEnv("KEY"); ok {
		cfg.Key = value
	}
	if raw, ok := os.LookupEnv("RESTORE"); ok {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return ServerConfig{}, fmt.Errorf("parse RESTORE %q: %w", raw, err)
		}
		cfg.Restore = value
	}
	return cfg, nil
}

func ParseAgent(args []string) (AgentConfig, error) {
	fs := flag.NewFlagSet("flag", flag.ContinueOnError)

	address := fs.String("a", "localhost:8080", "server address")
	key := fs.String("k", "", "key")
	reportInterval := fs.Int("r", 10, "report interval")
	pollinterval := fs.Int("p", 2, "poll interval")
	rateLimit := fs.Int("l", 1, "request limit")
	legacyUpdates := fs.Bool("legacy-updates", false, "agent updates type")

	err := fs.Parse(args)
	if err != nil {
		return AgentConfig{}, err
	}

	cfg := AgentConfig{
		Address:        *address,
		ReportInterval: time.Duration(*reportInterval) * time.Second,
		PollInterval:   time.Duration(*pollinterval) * time.Second,
		LegacyUpdates:  *legacyUpdates,
		Key:            *key,
		RateLimit:      *rateLimit,
	}

	envAddress, ok := os.LookupEnv("ADDRESS")
	if ok {
		cfg.Address = envAddress
	}
	envKey, ok := os.LookupEnv("KEY")
	if ok {
		cfg.Key = envKey
	}

	envReportInterval, ok := os.LookupEnv("REPORT_INTERVAL")
	if ok {
		seconds, err := strconv.Atoi(envReportInterval)
		if err != nil {
			return AgentConfig{}, fmt.Errorf("parse REPORT_INTERVAL: %w", err)
		}
		cfg.ReportInterval = time.Duration(seconds) * time.Second
	}

	envPollInterval, ok := os.LookupEnv("POLL_INTERVAL")
	if ok {
		seconds, err := strconv.Atoi(envPollInterval)
		if err != nil {
			return AgentConfig{}, fmt.Errorf("parse POLL_INTERVAL: %w", err)
		}
		cfg.PollInterval = time.Duration(seconds) * time.Second

	}
	envRateLimit, ok := os.LookupEnv("RATE_LIMIT")
	if ok {
		cfg.RateLimit, err = strconv.Atoi(envRateLimit)
		if err != nil {
			return AgentConfig{}, fmt.Errorf("parse RATE_LIMIT: %w", err)
		}

	}

	if cfg.RateLimit <= 0 {
		return AgentConfig{}, fmt.Errorf("RATE_LIMIT must be > 0")
	}
	if raw, ok := os.LookupEnv("LEGACY_UPDATES"); ok {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return AgentConfig{}, fmt.Errorf("parse LEGACY_UPDATES %q: %w", raw, err)
		}
		cfg.LegacyUpdates = value
	}

	return cfg, nil
}
