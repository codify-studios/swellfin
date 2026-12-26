package protocol

import (
	"time"

	"github.com/google/uuid"
)

const (
	MaxMessageBytes       = 128 * 1024
	MaxCSRBytes           = 8 * 1024
	MaxAgentVersionLength = 64

	MaxCertificateBytes       = 16 * 1024
	MaxCertificateChainLength = 4

	HeartbeatInterval = 15 * time.Second
	MaxPollWait       = 20 * time.Second
	CommandLease      = 60 * time.Second
)

// Identity represents the server-authorized identity of an agent.
type Identity struct {
	AgentID     uuid.UUID `json:"agentId"`
	WorkspaceID uuid.UUID `json:"workspaceId"`
	TargetID    uuid.UUID `json:"targetId"`
}

// Credential contains the public certificate chain.
// Private keys are generated and retained by the agent.
type Credential struct {
	ID               uuid.UUID `json:"id"`
	CertificateChain [][]byte  `json:"certificateChain"`
	ExpiresAt        time.Time `json:"expiresAt"`
}

// EnrollmentRequest uses a one-time token supplied through
// the HTTP Authorization header, not the JSON request body.
type EnrollmentRequest struct {
	SupportedVersions []Version `json:"supportedVersions"`
	CSR               []byte    `json:"csr"`
}

type EnrollmentResponse struct {
	Version    Version    `json:"version"`
	Identity   Identity   `json:"identity"`
	Credential Credential `json:"credential"`
}

// HelloRequest negotiates a protocol version after the
// agent has authenticated using its machine certificate.
type HelloRequest struct {
	SupportedVersions []Version `json:"supportedVersions"`
	AgentVersion      string    `json:"agentVersion"`
}

// TransportInfo is populated by the server using the
// actual negotiated TLS connection state.
type TransportInfo struct {
	TLSVersion        uint16 `json:"tlsVersion"`
	KeyExchangeGroup  uint16 `json:"keyExchangeGroup"`
	HybridKeyExchange bool   `json:"hybridKeyExchange"`
}

type HelloResponse struct {
	Version                  Version       `json:"version"`
	SessionID                uuid.UUID     `json:"sessionId"`
	Identity                 Identity      `json:"identity"`
	HeartbeatIntervalSeconds int           `json:"heartbeatIntervalSeconds"`
	Transport                TransportInfo `json:"transport"`
}

// SessionRef identifies the current negotiated agent session.
// The session ID is not a replacement for mTLS authentication.
type SessionRef struct {
	Version   Version   `json:"version"`
	SessionID uuid.UUID `json:"sessionId"`
}

type HeartbeatRequest struct {
	Session SessionRef `json:"session"`
}

type HeartbeatResponse struct {
	ServerTime time.Time     `json:"serverTime"`
	Transport  TransportInfo `json:"transport"`
}

type CommandKind string

const (
	CommandNoop CommandKind = "noop"
)

// Command represents one explicitly permitted operation.
// Arbitrary shell commands are not part of this protocol.
type Command struct {
	ID             uuid.UUID   `json:"id"`
	DeliveryID     uuid.UUID   `json:"deliveryId"`
	Kind           CommandKind `json:"kind"`
	LeaseExpiresAt time.Time   `json:"leaseExpiresAt"`
}

type PollRequest struct {
	Session SessionRef `json:"session"`
}

type PollResponse struct {
	Command *Command `json:"command,omitempty"`
}

type CommandOutcome string

const (
	CommandSucceeded CommandOutcome = "succeeded"
	CommandFailed    CommandOutcome = "failed"
)

type CommandErrorCode string

const (
	CommandErrorNone            CommandErrorCode = ""
	CommandErrorExecutionFailed CommandErrorCode = "execution_failed"
	CommandErrorUnsupported     CommandErrorCode = "unsupported_command"
	CommandErrorExpired         CommandErrorCode = "command_expired"
)

type CommandResultRequest struct {
	Session    SessionRef       `json:"session"`
	CommandID  uuid.UUID        `json:"commandId"`
	DeliveryID uuid.UUID        `json:"deliveryId"`
	Outcome    CommandOutcome   `json:"outcome"`
	ErrorCode  CommandErrorCode `json:"errorCode"`
}

type CommandResultResponse struct {
	Accepted bool `json:"accepted"`
}

// RotateCredentialRequest requests a new certificate
// for a newly generated agent key.
type RotateCredentialRequest struct {
	Session SessionRef `json:"session"`
	CSR     []byte     `json:"csr"`
}

type RotateCredentialResponse struct {
	Credential Credential `json:"credential"`
}
