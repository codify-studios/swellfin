package bootstrap

import (
	"context"

	"github.com/codify-studios/swellfin/internal/config"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
	"github.com/codify-studios/swellfin/internal/platform/security/keyproviders"
)

func newSecretEncryption(
	ctx context.Context,
	cfg config.SecretsConfig,
) (*encryption.Service, func(), error) {
	return keyproviders.Open(ctx, cfg)
}
