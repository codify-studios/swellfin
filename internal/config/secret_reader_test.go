package config

import (
	"strings"
	"testing"
)

func TestSecretsHistoricalReader(t *testing.T) {
	t.Run("reader disabled by default", func(t *testing.T) {
		cfg := secretsFromEnv(func(key string) string {
			if key == "SWELLFIN_SECRETS_KEYRING_FILE" {
				return "/etc/swellfin/keyring.json"
			}

			return ""
		})

		if cfg.Provider != "local" ||
			cfg.Reader != nil {
			t.Fatal("unexpected default provider configuration")
		}

		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("historical local reader", func(t *testing.T) {
		values := map[string]string{
			"SWELLFIN_SECRETS_PROVIDER":            "local",
			"SWELLFIN_SECRETS_KEYRING_FILE":        "/etc/swellfin/active.json",
			"SWELLFIN_SECRETS_READER_PROVIDER":     "local",
			"SWELLFIN_SECRETS_READER_KEYRING_FILE": "/etc/swellfin/previous.json",
		}

		cfg := secretsFromEnv(func(key string) string {
			return values[key]
		})

		if cfg.Reader == nil ||
			cfg.Reader.Provider != "local" ||
			cfg.Reader.KeyringFile != "/etc/swellfin/previous.json" {
			t.Fatal("historical local reader was not configured")
		}

		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("historical OpenBao reader", func(t *testing.T) {
		values := map[string]string{
			"SWELLFIN_SECRETS_KEYRING_FILE":               "/etc/swellfin/active.json",
			"SWELLFIN_SECRETS_READER_PROVIDER":            "openbao",
			"SWELLFIN_SECRETS_READER_OPENBAO_ADDR":        "https://openbao.example.com:8200",
			"SWELLFIN_SECRETS_READER_OPENBAO_INSTANCE_ID": "previous-openbao",
			"SWELLFIN_SECRETS_READER_OPENBAO_TOKEN_FILE":  "/etc/swellfin/openbao-token",
		}

		cfg := secretsFromEnv(func(key string) string {
			return values[key]
		})

		if cfg.Reader == nil ||
			cfg.Reader.Provider != "openbao" ||
			cfg.Reader.OpenBao.Mount != "transit" ||
			cfg.Reader.OpenBao.KeyName != "swellfin" ||
			cfg.Reader.OpenBao.InstanceID != "previous-openbao" {
			t.Fatal("incorrect historical OpenBao configuration")
		}

		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSecretsHistoricalReaderValidation(t *testing.T) {
	tests := []struct {
		name     string
		values   map[string]string
		expected string
	}{
		{
			name: "reader settings without provider",
			values: map[string]string{
				"SWELLFIN_SECRETS_READER_KEYRING_FILE": "/etc/swellfin/previous.json",
			},
			expected: "SWELLFIN_SECRETS_READER_PROVIDER",
		},
		{
			name: "unsupported reader",
			values: map[string]string{
				"SWELLFIN_SECRETS_READER_PROVIDER": "vault",
			},
			expected: "SWELLFIN_SECRETS_READER_PROVIDER",
		},
		{
			name: "missing reader keyring",
			values: map[string]string{
				"SWELLFIN_SECRETS_READER_PROVIDER": "local",
			},
			expected: "SWELLFIN_SECRETS_READER_KEYRING_FILE",
		},
		{
			name: "relative reader keyring",
			values: map[string]string{
				"SWELLFIN_SECRETS_READER_PROVIDER":     "local",
				"SWELLFIN_SECRETS_READER_KEYRING_FILE": "previous.json",
			},
			expected: "SWELLFIN_SECRETS_READER_KEYRING_FILE",
		},
		{
			name: "missing OpenBao reader address",
			values: map[string]string{
				"SWELLFIN_SECRETS_READER_PROVIDER": "openbao",
			},
			expected: "SWELLFIN_SECRETS_READER_OPENBAO_ADDR",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := secretsFromEnv(func(key string) string {
				switch key {
				case "SWELLFIN_SECRETS_PROVIDER":
					return "local"

				case "SWELLFIN_SECRETS_KEYRING_FILE":
					return "/etc/swellfin/active.json"

				default:
					return tt.values[key]
				}
			})

			err := cfg.Validate()

			if err == nil ||
				!strings.Contains(err.Error(), tt.expected) {
				t.Fatalf(
					"expected validation error for %s, got %v",
					tt.expected,
					err,
				)
			}
		})
	}
}

func TestLoadSecretMaintenanceWithoutValkey(t *testing.T) {
	t.Setenv(
		"SWELLFIN_DATABASE_URL",
		"postgres://example.invalid/swellfin_test",
	)

	t.Setenv("SWELLFIN_VALKEY_URL", "")

	t.Setenv("SWELLFIN_SECRETS_PROVIDER", "local")

	t.Setenv(
		"SWELLFIN_SECRETS_KEYRING_FILE",
		"/etc/swellfin/keyring.json",
	)

	cfg, err := LoadSecretMaintenance()
	if err != nil {
		t.Fatal(err)
	}

	if cfg.DatabaseURL !=
		"postgres://example.invalid/swellfin_test" ||
		cfg.Secrets.Provider != "local" ||
		cfg.Secrets.KeyringFile != "/etc/swellfin/keyring.json" {
		t.Fatal("unexpected maintenance configuration")
	}
}

func TestLoadSecretMaintenanceRequiresDatabase(t *testing.T) {
	t.Setenv("SWELLFIN_DATABASE_URL", "")

	if _, err := LoadSecretMaintenance(); err == nil {
		t.Fatal("maintenance must require a database URL")
	}
}
