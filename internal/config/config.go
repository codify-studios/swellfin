package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

type LoggingConfig struct {
	Level  string
	Format string
}

type Config struct {
	HTTPAddress         string
	DatabaseURL         string
	ValkeyURL           string
	SessionCookieSecure bool
	Logging             LoggingConfig
	Secrets             SecretsConfig
}

func loadEnvironment() error {
	if err := godotenv.Load(); err != nil &&
		!errors.Is(err, os.ErrNotExist) {
		return err
	}

	return nil
}

func loggingFromEnv() LoggingConfig {
	return LoggingConfig{
		Level:  os.Getenv("SWELLFIN_LOG_LEVEL"),
		Format: os.Getenv("SWELLFIN_LOG_FORMAT"),
	}
}

func LoadLogging() (LoggingConfig, error) {
	if err := loadEnvironment(); err != nil {
		return LoggingConfig{}, err
	}

	return loggingFromEnv(), nil
}

func Load() (Config, error) {
	if err := loadEnvironment(); err != nil {
		return Config{}, err
	}

	cfg := Config{
		HTTPAddress:         os.Getenv("SWELLFIN_HTTP_ADDR"),
		DatabaseURL:         os.Getenv("SWELLFIN_DATABASE_URL"),
		ValkeyURL:           os.Getenv("SWELLFIN_VALKEY_URL"),
		SessionCookieSecure: true,
		Logging:             loggingFromEnv(),
		Secrets:             secretsFromEnv(os.Getenv),
	}

	if cfg.HTTPAddress == "" {
		cfg.HTTPAddress = "127.0.0.1:8080"
	}

	if cfg.DatabaseURL == "" {
		return Config{}, errors.New(
			"SWELLFIN_DATABASE_URL is required",
		)
	}

	if cfg.ValkeyURL == "" {
		return Config{}, errors.New(
			"SWELLFIN_VALKEY_URL is required",
		)
	}

	if value, exists := os.LookupEnv(
		"SWELLFIN_SESSION_COOKIE_SECURE",
	); exists {
		secure, err := strconv.ParseBool(value)
		if err != nil {
			return Config{}, fmt.Errorf(
				"invalid SWELLFIN_SESSION_COOKIE_SECURE: %w",
				err,
			)
		}

		cfg.SessionCookieSecure = secure
	}

	return cfg, nil
}
