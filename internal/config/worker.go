package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

type WorkerConfig struct {
	DatabaseURL   string
	HealthAddress string
	Concurrency   int
	Logging       LoggingConfig
}

func LoadWorker() (WorkerConfig, error) {
	if err := loadEnvironment(); err != nil {
		return WorkerConfig{}, err
	}

	return workerConfigFromEnv(os.Getenv)
}

func workerConfigFromEnv(
	getenv func(string) string,
) (WorkerConfig, error) {
	cfg := WorkerConfig{
		DatabaseURL: getenv("SWELLFIN_DATABASE_URL"),
		HealthAddress: getenv(
			"SWELLFIN_WORKER_HEALTH_ADDR",
		),
		Concurrency: jobs.DefaultWorkerConcurrency,

		Logging: LoggingConfig{
			Level:  getenv("SWELLFIN_LOG_LEVEL"),
			Format: getenv("SWELLFIN_LOG_FORMAT"),
		},
	}

	if cfg.DatabaseURL == "" {
		return WorkerConfig{}, errors.New(
			"SWELLFIN_DATABASE_URL is required",
		)
	}

	if cfg.HealthAddress == "" {
		cfg.HealthAddress = "127.0.0.1:8081"
	}

	_, port, err := net.SplitHostPort(
		cfg.HealthAddress,
	)
	if err != nil {
		return WorkerConfig{}, errors.New(
			"invalid SWELLFIN_WORKER_HEALTH_ADDR",
		)
	}

	portNumber, err := strconv.Atoi(port)
	if err != nil ||
		portNumber < 1 ||
		portNumber > 65535 {
		return WorkerConfig{}, errors.New(
			"invalid SWELLFIN_WORKER_HEALTH_ADDR port",
		)
	}

	if value := getenv(
		"SWELLFIN_WORKER_CONCURRENCY",
	); value != "" {
		concurrency, err := strconv.Atoi(value)
		if err != nil ||
			concurrency < 1 ||
			concurrency > jobs.MaxWorkerConcurrency {
			return WorkerConfig{}, fmt.Errorf(
				"SWELLFIN_WORKER_CONCURRENCY must be between 1 and %d",
				jobs.MaxWorkerConcurrency,
			)
		}

		cfg.Concurrency = concurrency
	}

	return cfg, nil
}
