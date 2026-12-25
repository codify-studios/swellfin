package config

import (
	"errors"
	"os"
	"path/filepath"
)

type SecretsConfig struct {
	Provider    string
	KeyringFile string
	OpenBao     OpenBaoConfig

	Reader *SecretProviderConfig
}

type SecretProviderConfig struct {
	Provider    string
	KeyringFile string
	OpenBao     OpenBaoConfig
}

type OpenBaoConfig struct {
	Address    string
	InstanceID string
	Mount      string
	KeyName    string
	Namespace  string
	TokenFile  string
	CAFile     string
}

type SecretMaintenanceConfig struct {
	DatabaseURL string
	Secrets     SecretsConfig
}

func secretsFromEnv(
	getenv func(string) string,
) SecretsConfig {
	active := secretProviderFromEnv(
		getenv,
		"SWELLFIN_SECRETS_",
	)

	if active.Provider == "" {
		active.Provider = "local"
	}

	active.applyDefaults()

	cfg := SecretsConfig{
		Provider:    active.Provider,
		KeyringFile: active.KeyringFile,
		OpenBao:     active.OpenBao,
	}

	reader := secretProviderFromEnv(
		getenv,
		"SWELLFIN_SECRETS_READER_",
	)

	if reader.configured() {
		reader.applyDefaults()

		cfg.Reader = &reader
	}

	return cfg
}

func secretProviderFromEnv(
	getenv func(string) string,
	prefix string,
) SecretProviderConfig {
	return SecretProviderConfig{
		Provider: getenv(
			prefix + "PROVIDER",
		),

		KeyringFile: getenv(
			prefix + "KEYRING_FILE",
		),

		OpenBao: OpenBaoConfig{
			Address: getenv(
				prefix + "OPENBAO_ADDR",
			),

			InstanceID: getenv(
				prefix + "OPENBAO_INSTANCE_ID",
			),

			Mount: getenv(
				prefix + "OPENBAO_MOUNT",
			),

			KeyName: getenv(
				prefix + "OPENBAO_KEY",
			),

			Namespace: getenv(
				prefix + "OPENBAO_NAMESPACE",
			),

			TokenFile: getenv(
				prefix + "OPENBAO_TOKEN_FILE",
			),

			CAFile: getenv(
				prefix + "OPENBAO_CA_FILE",
			),
		},
	}
}

func (cfg SecretProviderConfig) configured() bool {
	return cfg.Provider != "" ||
		cfg.KeyringFile != "" ||
		cfg.OpenBao != (OpenBaoConfig{})
}

func (cfg *SecretProviderConfig) applyDefaults() {
	if cfg.OpenBao.Mount == "" {
		cfg.OpenBao.Mount = "transit"
	}

	if cfg.OpenBao.KeyName == "" {
		cfg.OpenBao.KeyName = "swellfin"
	}
}

func (cfg SecretsConfig) ActiveProvider() SecretProviderConfig {
	return SecretProviderConfig{
		Provider:    cfg.Provider,
		KeyringFile: cfg.KeyringFile,
		OpenBao:     cfg.OpenBao,
	}
}

// Validate checks the active provider and optional historical reader.
//
// Keyring contents and external provider availability are validated
// during initialization.
func (cfg SecretsConfig) Validate() error {
	if err := cfg.ActiveProvider().validate(
		"SWELLFIN_SECRETS_",
	); err != nil {
		return err
	}

	if cfg.Reader != nil {
		return cfg.Reader.validate(
			"SWELLFIN_SECRETS_READER_",
		)
	}

	return nil
}

func (cfg SecretProviderConfig) validate(
	prefix string,
) error {
	switch cfg.Provider {
	case "local":
		if !filepath.IsAbs(cfg.KeyringFile) {
			return errors.New(
				prefix + "KEYRING_FILE must be an absolute path",
			)
		}

	case "openbao":
		if cfg.OpenBao.Address == "" {
			return errors.New(
				prefix + "OPENBAO_ADDR is required",
			)
		}

		if cfg.OpenBao.InstanceID == "" {
			return errors.New(
				prefix + "OPENBAO_INSTANCE_ID is required",
			)
		}

		if cfg.OpenBao.Mount == "" {
			return errors.New(
				prefix + "OPENBAO_MOUNT is required",
			)
		}

		if cfg.OpenBao.KeyName == "" {
			return errors.New(
				prefix + "OPENBAO_KEY is required",
			)
		}

		if !filepath.IsAbs(cfg.OpenBao.TokenFile) {
			return errors.New(
				prefix + "OPENBAO_TOKEN_FILE must be an absolute path",
			)
		}

		if cfg.OpenBao.CAFile != "" &&
			!filepath.IsAbs(cfg.OpenBao.CAFile) {
			return errors.New(
				prefix + "OPENBAO_CA_FILE must be an absolute path",
			)
		}

	default:
		return errors.New(
			"unsupported " + prefix + "PROVIDER",
		)
	}

	return nil
}

// LoadSecretMaintenance loads only configuration required for
// administrative secret operations.
//
// Database-only maintenance commands do not require Valkey or a
// running HTTP server. Provider validation is performed separately
// when cryptographic operations are requested.
func LoadSecretMaintenance() (SecretMaintenanceConfig, error) {
	if err := loadEnvironment(); err != nil {
		return SecretMaintenanceConfig{}, err
	}

	cfg := SecretMaintenanceConfig{
		DatabaseURL: os.Getenv("SWELLFIN_DATABASE_URL"),
		Secrets:     secretsFromEnv(os.Getenv),
	}

	if cfg.DatabaseURL == "" {
		return SecretMaintenanceConfig{}, errors.New(
			"SWELLFIN_DATABASE_URL is required",
		)
	}

	return cfg, nil
}
