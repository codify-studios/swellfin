package config

import (
	"strings"
	"testing"
)

func TestSecretsConfigFromEnv(t *testing.T) {
	t.Run("default local provider", func(t *testing.T) {
		cfg := secretsFromEnv(
			func(string) string {
				return ""
			},
		)

		if cfg.Provider != "local" {
			t.Fatal("local provider is not the default")
		}

		if cfg.OpenBao.Mount != "transit" {
			t.Fatal("unexpected default Transit mount")
		}

		if cfg.OpenBao.KeyName != "swellfin" {
			t.Fatal("unexpected default Transit key")
		}

		if err := cfg.Validate(); err == nil {
			t.Fatal("missing local keyring accepted")
		}
	})

	t.Run("local provider", func(t *testing.T) {
		env := map[string]string{
			"SWELLFIN_SECRETS_PROVIDER":     "local",
			"SWELLFIN_SECRETS_KEYRING_FILE": "/run/secrets/keyring.json",
		}

		cfg := secretsFromEnv(
			func(name string) string {
				return env[name]
			},
		)

		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}

		if cfg.KeyringFile != "/run/secrets/keyring.json" {
			t.Fatal("incorrect keyring file")
		}
	})

	t.Run("OpenBao provider", func(t *testing.T) {
		env := map[string]string{
			"SWELLFIN_SECRETS_PROVIDER":            "openbao",
			"SWELLFIN_SECRETS_OPENBAO_ADDR":        "https://bao.example.com:8200",
			"SWELLFIN_SECRETS_OPENBAO_INSTANCE_ID": "primary",
			"SWELLFIN_SECRETS_OPENBAO_MOUNT":       "transit",
			"SWELLFIN_SECRETS_OPENBAO_KEY":         "production",
			"SWELLFIN_SECRETS_OPENBAO_NAMESPACE":   "platform",
			"SWELLFIN_SECRETS_OPENBAO_TOKEN_FILE":  "/run/secrets/bao-token",
			"SWELLFIN_SECRETS_OPENBAO_CA_FILE":     "/etc/ssl/bao-ca.pem",
		}

		cfg := secretsFromEnv(
			func(name string) string {
				return env[name]
			},
		)

		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}

		if cfg.Provider != "openbao" ||
			cfg.OpenBao.InstanceID != "primary" ||
			cfg.OpenBao.KeyName != "production" ||
			cfg.OpenBao.Namespace != "platform" {
			t.Fatal("incorrect OpenBao configuration")
		}
	})
}

func TestSecretsConfigValidation(t *testing.T) {
	validOpenBao := OpenBaoConfig{
		Address:    "https://bao.example.com:8200",
		InstanceID: "primary",
		Mount:      "transit",
		KeyName:    "swellfin",
		TokenFile:  "/run/secrets/bao-token",
	}

	tests := []struct {
		name string
		cfg  SecretsConfig
	}{
		{
			name: "unsupported provider",

			cfg: SecretsConfig{
				Provider: "vault",
			},
		},
		{
			name: "unsupported arbitrary provider",

			cfg: SecretsConfig{
				Provider: "invalid-sensitive-provider-value",
			},
		},
		{
			name: "missing local keyring",

			cfg: SecretsConfig{
				Provider: "local",
			},
		},
		{
			name: "relative local keyring path",

			cfg: SecretsConfig{
				Provider:    "local",
				KeyringFile: "keyring.json",
			},
		},
		{
			name: "missing OpenBao settings",

			cfg: SecretsConfig{
				Provider: "openbao",
			},
		},
		{
			name: "relative OpenBao token path",

			cfg: SecretsConfig{
				Provider: "openbao",

				OpenBao: OpenBaoConfig{
					Address:    validOpenBao.Address,
					InstanceID: validOpenBao.InstanceID,
					Mount:      validOpenBao.Mount,
					KeyName:    validOpenBao.KeyName,
					TokenFile:  "bao-token",
				},
			},
		},
		{
			name: "relative OpenBao CA path",

			cfg: SecretsConfig{
				Provider: "openbao",

				OpenBao: OpenBaoConfig{
					Address:    validOpenBao.Address,
					InstanceID: validOpenBao.InstanceID,
					Mount:      validOpenBao.Mount,
					KeyName:    validOpenBao.KeyName,
					TokenFile:  validOpenBao.TokenFile,
					CAFile:     "bao-ca.pem",
				},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.cfg.Validate()

			if err == nil {
				t.Fatal("invalid configuration accepted")
			}

			if strings.Contains(
				err.Error(),
				"invalid-sensitive-provider-value",
			) {
				t.Fatal("configuration value exposed")
			}
		})
	}
}
