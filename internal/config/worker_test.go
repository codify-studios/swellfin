package config

import (
	"testing"

	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

func TestWorkerConfigDefaults(t *testing.T) {
	env := map[string]string{
		"SWELLFIN_DATABASE_URL": "postgres://localhost/swellfin",
	}

	cfg, err := workerConfigFromEnv(
		func(key string) string {
			return env[key]
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.DatabaseURL != env["SWELLFIN_DATABASE_URL"] {
		t.Fatal("unexpected database URL")
	}

	if cfg.HealthAddress != "127.0.0.1:8081" {
		t.Fatalf(
			"unexpected health address: %s",
			cfg.HealthAddress,
		)
	}

	if cfg.Concurrency != jobs.DefaultWorkerConcurrency {
		t.Fatalf(
			"unexpected concurrency: %d",
			cfg.Concurrency,
		)
	}
}

func TestWorkerConfigOverrides(t *testing.T) {
	env := map[string]string{
		"SWELLFIN_DATABASE_URL":       "postgres://localhost/swellfin",
		"SWELLFIN_WORKER_HEALTH_ADDR": "[::1]:9090",
		"SWELLFIN_WORKER_CONCURRENCY": "8",
		"SWELLFIN_LOG_LEVEL":          "debug",
		"SWELLFIN_LOG_FORMAT":         "json",
	}

	cfg, err := workerConfigFromEnv(
		func(key string) string {
			return env[key]
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.HealthAddress != "[::1]:9090" {
		t.Fatal("health address override was not applied")
	}

	if cfg.Concurrency != 8 {
		t.Fatal("concurrency override was not applied")
	}

	if cfg.Logging.Level != "debug" {
		t.Fatal("logging level override was not applied")
	}

	if cfg.Logging.Format != "json" {
		t.Fatal("logging format override was not applied")
	}
}

func TestWorkerConfigValidation(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{
			name: "missing database URL",
			key:  "SWELLFIN_DATABASE_URL",
		},
		{
			name:  "missing health port",
			key:   "SWELLFIN_WORKER_HEALTH_ADDR",
			value: "localhost",
		},
		{
			name:  "invalid health port",
			key:   "SWELLFIN_WORKER_HEALTH_ADDR",
			value: "localhost:invalid",
		},
		{
			name:  "zero health port",
			key:   "SWELLFIN_WORKER_HEALTH_ADDR",
			value: "localhost:0",
		},
		{
			name:  "oversized health port",
			key:   "SWELLFIN_WORKER_HEALTH_ADDR",
			value: "localhost:65536",
		},
		{
			name:  "zero concurrency",
			key:   "SWELLFIN_WORKER_CONCURRENCY",
			value: "0",
		},
		{
			name:  "negative concurrency",
			key:   "SWELLFIN_WORKER_CONCURRENCY",
			value: "-1",
		},
		{
			name:  "oversized concurrency",
			key:   "SWELLFIN_WORKER_CONCURRENCY",
			value: "17",
		},
		{
			name:  "invalid concurrency",
			key:   "SWELLFIN_WORKER_CONCURRENCY",
			value: "invalid",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{
				"SWELLFIN_DATABASE_URL": "postgres://localhost/swellfin",
			}

			env[tt.key] = tt.value

			_, err := workerConfigFromEnv(
				func(key string) string {
					return env[key]
				},
			)
			if err == nil {
				t.Fatal("expected configuration validation error")
			}
		})
	}
}
