package agents

import (
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

const (
	DefaultEnrollmentTokenTTL = 10 * time.Minute
	MaxEnrollmentTokenTTL     = 15 * time.Minute
)

type EnrollmentTokenSummary struct {
	ID          uuid.UUID  `json:"id"`
	WorkspaceID uuid.UUID  `json:"workspaceId"`
	TargetID    uuid.UUID  `json:"targetId"`
	CreatedBy   uuid.UUID  `json:"createdBy"`
	CreatedAt   time.Time  `json:"createdAt"`
	ExpiresAt   time.Time  `json:"expiresAt"`
	ConsumedAt  *time.Time `json:"consumedAt"`
	RevokedAt   *time.Time `json:"revokedAt"`
}

type CreateEnrollmentTokenResult struct {
	Metadata EnrollmentTokenSummary   `json:"metadata"`
	Token    security.EnrollmentToken `json:"-"`
}

type AgentSummary struct {
	Identity         protocol.Identity `json:"identity"`
	ProtocolVersion  *protocol.Version `json:"protocolVersion"`
	AgentVersion     string            `json:"agentVersion"`
	SessionStartedAt *time.Time        `json:"sessionStartedAt"`
	LastSeenAt       *time.Time        `json:"lastSeenAt"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        time.Time         `json:"updatedAt"`
	RevokedAt        *time.Time        `json:"revokedAt"`
}

type CredentialState string

const (
	CredentialPending CredentialState = "pending"
	CredentialActive  CredentialState = "active"
	CredentialRevoked CredentialState = "revoked"
)

type CredentialSummary struct {
	ID          uuid.UUID       `json:"id"`
	AgentID     uuid.UUID       `json:"agentId"`
	State       CredentialState `json:"state"`
	NotBefore   time.Time       `json:"notBefore"`
	ExpiresAt   time.Time       `json:"expiresAt"`
	CreatedAt   time.Time       `json:"createdAt"`
	ActivatedAt *time.Time      `json:"activatedAt"`
	RevokedAt   *time.Time      `json:"revokedAt"`
}
