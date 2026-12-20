package config_test

import (
	"flag"
	"os"
	"testing"
	"time"

	"github.com/ifox777/metrics-alerting/internal/config"
	"github.com/stretchr/testify/require"
)

func clearConfigEnv(t *testing.T) {
	t.Helper()

	for _, key := range []string{"ADDRESS", "REPORT_INTERVAL", "POLL_INTERVAL", "LEGACY_UPDATES", "STORE_INTERVAL", "FILE_STORAGE_PATH", "RESTORE", "DATABASE_DSN", "KEY", "RATE_LIMIT"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
}

func wantServerConfig(address string) config.ServerConfig {
	return config.ServerConfig{
		Address:         address,
		StoreInterval:   300 * time.Second,
		FileStoragePath: "",
		Restore:         true,
	}
}

func TestParseServer(t *testing.T) {
	clearConfigEnv(t)
	tests := []struct {
		name    string
		args    []string
		want    config.ServerConfig
		wantErr bool
	}{
		{
			name: "defaults with nil arguments",
			want: wantServerConfig("localhost:8080"),
		},
		{
			name: "defaults with empty arguments",
			args: []string{},
			want: wantServerConfig("localhost:8080"),
		},
		{
			name: "custom address",
			args: []string{"-a", "localhost:9090"},
			want: wantServerConfig("localhost:9090"),
		},
		{
			name: "address with equals sign",
			args: []string{"-a=127.0.0.1:9091"},
			want: wantServerConfig("127.0.0.1:9091"),
		},
		{name: "unknown flag", args: []string{"-unknown"}, wantErr: true},
		{name: "invalid restore flag value", args: []string{"-r=3"}, wantErr: true},
		{name: "poll flag belongs to agent", args: []string{"-p", "1"}, wantErr: true},
		{name: "missing address", args: []string{"-a"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := config.ParseServer(tt.args)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestParseAgent(t *testing.T) {
	clearConfigEnv(t)

	tests := []struct {
		name    string
		args    []string
		want    config.AgentConfig
		wantErr bool
	}{
		{
			name: "defaults with nil arguments",
			want: config.AgentConfig{
				Address: "localhost:8080", ReportInterval: 10 * time.Second, PollInterval: 2 * time.Second, RateLimit: 1,
			},
		},
		{
			name: "defaults with empty arguments",
			args: []string{},
			want: config.AgentConfig{
				Address: "localhost:8080", ReportInterval: 10 * time.Second, PollInterval: 2 * time.Second, RateLimit: 1,
			},
		},
		{
			name: "custom address preserves intervals",
			args: []string{"-a", "localhost:9090"},
			want: config.AgentConfig{
				Address: "localhost:9090", ReportInterval: 10 * time.Second, PollInterval: 2 * time.Second, RateLimit: 1,
			},
		},
		{
			name: "custom report interval in seconds",
			args: []string{"-r", "3"},
			want: config.AgentConfig{
				Address: "localhost:8080", ReportInterval: 3 * time.Second, PollInterval: 2 * time.Second, RateLimit: 1,
			},
		},
		{
			name: "custom poll interval in seconds",
			args: []string{"-p", "5"},
			want: config.AgentConfig{
				Address: "localhost:8080", ReportInterval: 10 * time.Second, PollInterval: 5 * time.Second, RateLimit: 1,
			},
		},
		{
			name: "all flags",
			args: []string{"-a", "127.0.0.1:9090", "-r", "7", "-p", "3"},
			want: config.AgentConfig{
				Address: "127.0.0.1:9090", ReportInterval: 7 * time.Second, PollInterval: 3 * time.Second, RateLimit: 1,
			},
		},
		{
			name: "all flags with equals signs",
			args: []string{"-p=4", "-r=9", "-a=localhost:9091"},
			want: config.AgentConfig{
				Address: "localhost:9091", ReportInterval: 9 * time.Second, PollInterval: 4 * time.Second, RateLimit: 1,
			},
		},
		{name: "unknown flag", args: []string{"-unknown"}, wantErr: true},
		{name: "nonnumeric report interval", args: []string{"-r", "invalid"}, wantErr: true},
		{name: "nonnumeric poll interval", args: []string{"-p", "invalid"}, wantErr: true},
		{name: "fractional report interval", args: []string{"-r", "1.5"}, wantErr: true},
		{name: "fractional poll interval", args: []string{"-p", "1.5"}, wantErr: true},
		{name: "missing address", args: []string{"-a"}, wantErr: true},
		{name: "missing report interval", args: []string{"-r"}, wantErr: true},
		{name: "missing poll interval", args: []string{"-p"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := config.ParseAgent(tt.args)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestParseHelp(t *testing.T) {
	clearConfigEnv(t)
	parsers := []struct {
		name  string
		parse func([]string) error
	}{
		{
			name: "server",
			parse: func(args []string) error {
				_, err := config.ParseServer(args)
				return err
			},
		},
		{
			name: "agent",
			parse: func(args []string) error {
				_, err := config.ParseAgent(args)
				return err
			},
		},
	}

	for _, parser := range parsers {
		t.Run(parser.name, func(t *testing.T) {
			for _, arg := range []string{"-h", "-help"} {
				t.Run(arg, func(t *testing.T) {
					err := parser.parse([]string{arg})
					require.ErrorIs(t, err, flag.ErrHelp)
				})
			}
		})
	}
}

func TestParseServerRepeatedCalls(t *testing.T) {
	clearConfigEnv(t)
	first, err := config.ParseServer([]string{"-a", "localhost:9090"})
	require.NoError(t, err)
	require.Equal(t, wantServerConfig("localhost:9090"), first)

	defaults, err := config.ParseServer(nil)
	require.NoError(t, err)
	require.Equal(t, wantServerConfig("localhost:8080"), defaults)

	_, err = config.ParseServer([]string{"-a", "localhost:9091", "-unknown"})
	require.Error(t, err)

	afterError, err := config.ParseServer(nil)
	require.NoError(t, err)
	require.Equal(t, wantServerConfig("localhost:8080"), afterError)

	require.Equal(t, wantServerConfig("localhost:9090"), first)
}

func TestParseAgentLegacyUpdates(t *testing.T) {
	clearConfigEnv(t)

	cfg, err := config.ParseAgent(nil)
	require.NoError(t, err)
	require.False(t, cfg.LegacyUpdates)

	cfg, err = config.ParseAgent([]string{"-legacy-updates"})
	require.NoError(t, err)
	require.True(t, cfg.LegacyUpdates)

	t.Setenv("LEGACY_UPDATES", "false")
	cfg, err = config.ParseAgent([]string{"-legacy-updates"})
	require.NoError(t, err)
	require.False(t, cfg.LegacyUpdates)

	t.Setenv("LEGACY_UPDATES", "true")
	cfg, err = config.ParseAgent(nil)
	require.NoError(t, err)
	require.True(t, cfg.LegacyUpdates)

	t.Setenv("LEGACY_UPDATES", "invalid")
	_, err = config.ParseAgent(nil)
	require.ErrorContains(t, err, "LEGACY_UPDATES")
}

func TestParseAgentRepeatedCalls(t *testing.T) {
	clearConfigEnv(t)
	first, err := config.ParseAgent([]string{"-a", "localhost:9090", "-r", "7", "-p", "3"})
	require.NoError(t, err)
	require.Equal(t, config.AgentConfig{
		Address: "localhost:9090", ReportInterval: 7 * time.Second, PollInterval: 3 * time.Second, RateLimit: 1,
	}, first)

	defaults, err := config.ParseAgent(nil)
	require.NoError(t, err)
	require.Equal(t, config.AgentConfig{
		Address: "localhost:8080", ReportInterval: 10 * time.Second, PollInterval: 2 * time.Second, RateLimit: 1,
	}, defaults)

	_, err = config.ParseAgent([]string{"-a", "localhost:9091", "-r", "8", "-p", "invalid"})
	require.Error(t, err)

	afterError, err := config.ParseAgent(nil)
	require.NoError(t, err)
	require.Equal(t, config.AgentConfig{
		Address: "localhost:8080", ReportInterval: 10 * time.Second, PollInterval: 2 * time.Second, RateLimit: 1,
	}, afterError)
	require.Equal(t, config.AgentConfig{
		Address: "localhost:9090", ReportInterval: 7 * time.Second, PollInterval: 3 * time.Second, RateLimit: 1,
	}, first)
}

func TestParsersIndependent(t *testing.T) {
	clearConfigEnv(t)
	agent, err := config.ParseAgent([]string{"-a", "localhost:9090", "-r", "7", "-p", "3"})
	require.NoError(t, err)
	require.Equal(t, config.AgentConfig{
		Address: "localhost:9090", ReportInterval: 7 * time.Second, PollInterval: 3 * time.Second, RateLimit: 1,
	}, agent)

	server, err := config.ParseServer([]string{"-a", "localhost:9091"})
	require.NoError(t, err)
	require.Equal(t, wantServerConfig("localhost:9091"), server)

	_, err = config.ParseServer([]string{"-p", "5"})
	require.Error(t, err)

	agentDefaults, err := config.ParseAgent(nil)
	require.NoError(t, err)
	require.Equal(t, config.AgentConfig{
		Address: "localhost:8080", ReportInterval: 10 * time.Second, PollInterval: 2 * time.Second, RateLimit: 1,
	}, agentDefaults)

	serverDefaults, err := config.ParseServer(nil)
	require.NoError(t, err)
	require.Equal(t, wantServerConfig("localhost:8080"), serverDefaults)
}

func TestEnvOverridesFlags(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("ADDRESS", "localhost:9090")
	t.Setenv("REPORT_INTERVAL", "7")
	t.Setenv("POLL_INTERVAL", "4")

	server, err := config.ParseServer([]string{"-a", "localhost:8081"})
	require.NoError(t, err)
	require.Equal(t, "localhost:9090", server.Address)

	agent, err := config.ParseAgent([]string{"-a", "localhost:8081", "-r", "11", "-p", "3"})
	require.NoError(t, err)
	require.Equal(t, config.AgentConfig{
		Address:        "localhost:9090",
		ReportInterval: 7 * time.Second,
		PollInterval:   4 * time.Second,
		RateLimit:      1,
	}, agent)
}

func TestParseKey(t *testing.T) {
	clearConfigEnv(t)

	tests := []struct {
		name    string
		args    []string
		env     string
		setEnv  bool
		want    string
		wantErr bool
	}{
		{name: "default"},
		{name: "flag", args: []string{"-k=flag-key"}, want: "flag-key"},
		{name: "separate flag argument", args: []string{"-k", "flag-key"}, want: "flag-key"},
		{name: "environment", env: "env-key", setEnv: true, want: "env-key"},
		{name: "environment overrides flag", args: []string{"-k=flag-key"}, env: "env-key", setEnv: true, want: "env-key"},
		{name: "empty environment overrides flag", args: []string{"-k=flag-key"}, setEnv: true},
		{name: "missing flag argument", args: []string{"-k"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setEnv {
				t.Setenv("KEY", tt.env)
			}

			server, serverErr := config.ParseServer(tt.args)
			agent, agentErr := config.ParseAgent(tt.args)
			if tt.wantErr {
				require.Error(t, serverErr)
				require.Error(t, agentErr)
				return
			}
			require.NoError(t, serverErr)
			require.NoError(t, agentErr)
			require.Equal(t, tt.want, server.Key)
			require.Equal(t, tt.want, agent.Key)
		})
	}
}

func TestParseAgentRateLimit(t *testing.T) {
	clearConfigEnv(t)

	tests := []struct {
		name    string
		args    []string
		env     string
		setEnv  bool
		want    int
		wantErr bool
	}{
		{name: "default", want: 1},
		{name: "flag", args: []string{"-l=3"}, want: 3},
		{name: "separate flag argument", args: []string{"-l", "3"}, want: 3},
		{name: "environment", env: "4", setEnv: true, want: 4},
		{name: "environment overrides flag", args: []string{"-l=2"}, env: "4", setEnv: true, want: 4},
		{name: "valid environment overrides zero flag", args: []string{"-l=0"}, env: "4", setEnv: true, want: 4},
		{name: "zero flag", args: []string{"-l=0"}, wantErr: true},
		{name: "negative flag", args: []string{"-l=-1"}, wantErr: true},
		{name: "nonnumeric flag", args: []string{"-l=abc"}, wantErr: true},
		{name: "missing flag argument", args: []string{"-l"}, wantErr: true},
		{name: "zero environment overrides valid flag", args: []string{"-l=3"}, env: "0", setEnv: true, wantErr: true},
		{name: "negative environment", env: "-1", setEnv: true, wantErr: true},
		{name: "nonnumeric environment", env: "abc", setEnv: true, wantErr: true},
		{name: "empty environment", setEnv: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setEnv {
				t.Setenv("RATE_LIMIT", tt.env)
			}

			cfg, err := config.ParseAgent(tt.args)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, cfg.RateLimit)
		})
	}
}

func TestParseServerStoreInterval(t *testing.T) {
	clearConfigEnv(t)

	cfg, err := config.ParseServer(nil)
	require.NoError(t, err)
	require.Equal(t, 300*time.Second, cfg.StoreInterval)

	cfg, err = config.ParseServer([]string{"-i", "15"})
	require.NoError(t, err)
	require.Equal(t, 15*time.Second, cfg.StoreInterval)

	t.Setenv("STORE_INTERVAL", "0")
	cfg, err = config.ParseServer([]string{"-i", "15"})
	require.NoError(t, err)
	require.Equal(t, time.Duration(0), cfg.StoreInterval)
}

func TestParseServerFileStoragePath(t *testing.T) {
	clearConfigEnv(t)

	cfg, err := config.ParseServer(nil)
	require.NoError(t, err)
	require.Empty(t, cfg.FileStoragePath)

	args := []string{"-f", "from-flag.json"}
	cfg, err = config.ParseServer(args)
	require.NoError(t, err)
	require.Equal(t, "from-flag.json", cfg.FileStoragePath)

	t.Setenv("FILE_STORAGE_PATH", "from-env.json")
	cfg, err = config.ParseServer(args)
	require.NoError(t, err)
	require.Equal(t, "from-env.json", cfg.FileStoragePath)

	t.Setenv("FILE_STORAGE_PATH", "")
	cfg, err = config.ParseServer(args)
	require.NoError(t, err)
	require.Empty(t, cfg.FileStoragePath)
}

func TestParseServerDatabaseDSN(t *testing.T) {
	clearConfigEnv(t)

	const flagDSN = "host=localhost dbname=from_flag"
	const envDSN = "host=localhost dbname=from_env"

	cfg, err := config.ParseServer(nil)
	require.NoError(t, err)
	require.Empty(t, cfg.DatabaseDSN)

	args := []string{"-d", flagDSN}
	cfg, err = config.ParseServer(args)
	require.NoError(t, err)
	require.Equal(t, flagDSN, cfg.DatabaseDSN)

	t.Setenv("DATABASE_DSN", envDSN)
	cfg, err = config.ParseServer(nil)
	require.NoError(t, err)
	require.Equal(t, envDSN, cfg.DatabaseDSN)

	cfg, err = config.ParseServer(args)
	require.NoError(t, err)
	require.Equal(t, envDSN, cfg.DatabaseDSN)

	t.Setenv("DATABASE_DSN", "")
	cfg, err = config.ParseServer(args)
	require.NoError(t, err)
	require.Empty(t, cfg.DatabaseDSN)
}

func TestParseServerRestore(t *testing.T) {
	clearConfigEnv(t)

	tests := []struct {
		name    string
		arg     string
		env     string
		want    bool
		wantErr bool
	}{
		{name: "flag disables restore", arg: "-r=false", want: false},
		{name: "bare flag enables restore", arg: "-r", want: true},
		{name: "environment disables restore", arg: "-r=true", env: "false", want: false},
		{name: "environment enables restore", arg: "-r=false", env: "true", want: true},
		{name: "invalid environment value", arg: "-r=true", env: "oops", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.env != "" {
				t.Setenv("RESTORE", tt.env)
			}
			cfg, err := config.ParseServer([]string{tt.arg})
			if tt.wantErr {
				require.ErrorContains(t, err, "RESTORE")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, cfg.Restore)
		})
	}
}
