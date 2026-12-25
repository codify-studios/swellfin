// Package keyproviders initializes explicitly configured encryption
// providers for the server and administrative CLI.
package keyproviders

import (
	"context"
	"sync"

	"github.com/codify-studios/swellfin/internal/config"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

// Open initializes exactly one active provider and optionally one
// historical reader.
//
// Historical readers are never fallback encryption destinations.
// They are registered only for explicitly identified historical keys.
func Open(
	ctx context.Context,
	cfg config.SecretsConfig,
) (*encryption.Service, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	if err := cfg.Validate(); err != nil {
		return nil, nil, err
	}

	active, closeActive, err := openProvider(
		ctx,
		cfg.ActiveProvider(),
	)
	if err != nil {
		return nil, nil, err
	}

	closeReader := func() {}

	var once sync.Once

	cleanup := func() {
		once.Do(func() {
			closeReader()
			closeActive()
		})
	}

	var readers []encryption.KeyProvider

	if cfg.Reader != nil {
		reader, release, err := openProvider(
			ctx,
			*cfg.Reader,
		)
		if err != nil {
			cleanup()

			return nil, nil, err
		}

		closeReader = release

		readers = append(readers, reader)
	}

	if err := ctx.Err(); err != nil {
		cleanup()

		return nil, nil, err
	}

	service, err := encryption.NewService(
		active,
		readers...,
	)
	if err != nil {
		cleanup()

		return nil, nil, err
	}

	return service, cleanup, nil
}

func openProvider(
	ctx context.Context,
	cfg config.SecretProviderConfig,
) (encryption.KeyProvider, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	switch cfg.Provider {
	case encryption.ProviderLocal:
		provider, err := encryption.LoadLocalProvider(
			cfg.KeyringFile,
		)
		if err != nil {
			return nil, nil, err
		}

		return provider, func() {}, nil

	case encryption.ProviderOpenBao:
		provider, err := encryption.NewOpenBaoProvider(
			ctx,
			encryption.OpenBaoConfig{
				Address:    cfg.OpenBao.Address,
				InstanceID: cfg.OpenBao.InstanceID,
				Mount:      cfg.OpenBao.Mount,
				KeyName:    cfg.OpenBao.KeyName,
				Namespace:  cfg.OpenBao.Namespace,
				TokenFile:  cfg.OpenBao.TokenFile,
				CAFile:     cfg.OpenBao.CAFile,
			},
		)
		if err != nil {
			return nil, nil, err
		}

		return provider, provider.Close, nil

	default:
		return nil,
			nil,
			encryption.ErrInvalidConfiguration
	}
}
