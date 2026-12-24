package targets

import (
	"context"

	"github.com/google/uuid"
)

func providerCatalog() []ProviderDefinition {
	return []ProviderDefinition{
		{
			ID:          ProviderDocker,
			Name:        "Docker Engine",
			Description: "Docker host, including supported Compose workloads.",
		},
		{
			ID:          ProviderPodman,
			Name:        "Podman",
			Description: "Podman host, including supported Compose workloads.",
		},
	}
}

func isSupportedProvider(provider Provider) bool {
	for _, definition := range providerCatalog() {
		if definition.ID == provider {
			return true
		}
	}

	return false
}

func (s *Service) ListProviders(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
) ([]ProviderDefinition, error) {
	if err := s.authorizeRead(ctx, userID, workspaceID); err != nil {
		return nil, err
	}

	return providerCatalog(), nil
}
