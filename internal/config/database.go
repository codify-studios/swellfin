package config

import (
	"errors"
	"os"
)

func LoadDatabaseURL() (string, error) {
	if err := loadEnvironment(); err != nil {
		return "", err
	}

	databaseURL := os.Getenv("SWELLFIN_DATABASE_URL")
	if databaseURL == "" {
		return "", errors.New(
			"SWELLFIN_DATABASE_URL is required",
		)
	}

	return databaseURL, nil
}
