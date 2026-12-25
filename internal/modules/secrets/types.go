package secrets

import (
	"time"

	"github.com/google/uuid"
)

type ScopeType string

const (
	ScopeWorkspace   ScopeType = "workspace"
	ScopeProject     ScopeType = "project"
	ScopeEnvironment ScopeType = "environment"
)

// Scope identifies the exact authorization boundary.
type Scope struct {
	WorkspaceID   uuid.UUID
	ProjectID     uuid.UUID
	EnvironmentID uuid.UUID
}

func (s Scope) Type() ScopeType {
	switch {
	case s.EnvironmentID != uuid.Nil:
		return ScopeEnvironment

	case s.ProjectID != uuid.Nil:
		return ScopeProject

	default:
		return ScopeWorkspace
	}
}

type CreateInput struct {
	Name  string
	Value []byte `json:"-"`
}

type UpdateValueInput struct {
	Value []byte `json:"-"`
}

// Summary contains metadata only. It must never contain a
// plaintext value, ciphertext or wrapped encryption key.
type Summary struct {
	ID            string     `json:"id"`
	WorkspaceID   string     `json:"workspaceId"`
	ProjectID     *string    `json:"projectId"`
	EnvironmentID *string    `json:"environmentId"`
	Scope         ScopeType  `json:"scope"`
	Name          string     `json:"name"`
	LatestVersion int64      `json:"latestVersion"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
	DisabledAt    *time.Time `json:"disabledAt"`
}

type VersionSummary struct {
	ID        string    `json:"id"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
}

type MutationResult struct {
	Secret  Summary
	Changed bool
}

type ListResponse struct {
	Secrets []Summary `json:"secrets"`
}

type VersionsResponse struct {
	Versions []VersionSummary `json:"versions"`
}
