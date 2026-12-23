package targets

import "time"

type Provider string

const (
	ProviderDocker Provider = "docker"
	ProviderPodman Provider = "podman"
)

// ProviderDefinition describes a selectable target kind. It does not
// imply that a particular host has connected or is ready for deployments.
type ProviderDefinition struct {
	ID          Provider `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
}

type ProvidersResponse struct {
	Providers []ProviderDefinition `json:"providers"`
}

type Summary struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"workspaceId"`
	Name        string     `json:"name"`
	Slug        string     `json:"slug"`
	Description string     `json:"description"`
	Provider    Provider   `json:"provider"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	ArchivedAt  *time.Time `json:"archivedAt"`
}

type CreateInput struct {
	Name        string   `json:"name"`
	Slug        string   `json:"slug"`
	Description string   `json:"description"`
	Provider    Provider `json:"provider"`
}

// The provider is immutable. Changing it requires creating a new target.
type UpdateInput struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
}

type UpdateResult struct {
	Target  Summary
	Changed bool
}

type LifecycleResult struct {
	Target  Summary
	Changed bool
}

type ListResponse struct {
	Targets []Summary `json:"targets"`
}
