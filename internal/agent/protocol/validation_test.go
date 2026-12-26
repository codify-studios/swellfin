package protocol

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type validatable interface {
	Validate() error
}

type validationCase struct {
	name    string
	message validatable
	wantErr error
}

func runValidationTests(
	t *testing.T,
	tests []validationCase,
) {
	t.Helper()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.message.Validate()

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf(
					"expected error %v, got %v",
					tt.wantErr,
					err,
				)
			}
		})
	}
}

func TestValidateEnrollment(t *testing.T) {
	versions := []Version{Version1}
	csr := []byte{1, 2, 3}

	runValidationTests(t, []validationCase{
		{
			name: "valid enrollment",
			message: EnrollmentRequest{
				SupportedVersions: versions,
				CSR:               csr,
			},
		},
		{
			name: "missing CSR",
			message: EnrollmentRequest{
				SupportedVersions: versions,
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "maximum CSR size",
			message: EnrollmentRequest{
				SupportedVersions: versions,
				CSR:               make([]byte, MaxCSRBytes),
			},
		},
		{
			name: "oversized CSR",
			message: EnrollmentRequest{
				SupportedVersions: versions,
				CSR:               make([]byte, MaxCSRBytes+1),
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "unsupported protocol",
			message: EnrollmentRequest{
				SupportedVersions: []Version{65535},
				CSR:               csr,
			},
			wantErr: ErrUnsupportedVersion,
		},
		{
			name: "missing protocol versions",
			message: EnrollmentRequest{
				CSR: csr,
			},
			wantErr: ErrInvalidVersionOffer,
		},
	})
}

func TestValidateIdentity(t *testing.T) {
	agentID := uuid.New()
	workspaceID := uuid.New()
	targetID := uuid.New()

	runValidationTests(t, []validationCase{
		{
			name: "valid identity",
			message: Identity{
				AgentID:     agentID,
				WorkspaceID: workspaceID,
				TargetID:    targetID,
			},
		},
		{
			name: "missing agent",
			message: Identity{
				WorkspaceID: workspaceID,
				TargetID:    targetID,
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "missing workspace",
			message: Identity{
				AgentID:  agentID,
				TargetID: targetID,
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "missing target",
			message: Identity{
				AgentID:     agentID,
				WorkspaceID: workspaceID,
			},
			wantErr: ErrInvalidMessage,
		},
	})
}

func TestValidateCredential(t *testing.T) {
	id := uuid.New()
	expiresAt := time.Now().Add(time.Hour)
	chain := [][]byte{{1, 2, 3}}

	runValidationTests(t, []validationCase{
		{
			name: "valid credential",
			message: Credential{
				ID:               id,
				CertificateChain: chain,
				ExpiresAt:        expiresAt,
			},
		},
		{
			name: "missing credential ID",
			message: Credential{
				CertificateChain: chain,
				ExpiresAt:        expiresAt,
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "missing expiration",
			message: Credential{
				ID:               id,
				CertificateChain: chain,
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "missing certificate chain",
			message: Credential{
				ID:        id,
				ExpiresAt: expiresAt,
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "empty certificate",
			message: Credential{
				ID:               id,
				CertificateChain: [][]byte{nil},
				ExpiresAt:        expiresAt,
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "oversized certificate",
			message: Credential{
				ID: id,
				CertificateChain: [][]byte{
					make([]byte, MaxCertificateBytes+1),
				},
				ExpiresAt: expiresAt,
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "too many certificates",
			message: Credential{
				ID: id,
				CertificateChain: make(
					[][]byte,
					MaxCertificateChainLength+1,
				),
				ExpiresAt: expiresAt,
			},
			wantErr: ErrInvalidMessage,
		},
	})
}

func TestValidateHello(t *testing.T) {
	versions := []Version{Version1}

	for _, version := range []string{
		"dev",
		"1.0.0",
		"v1.0.0-rc.1",
		"v1.0.0+build",
		strings.Repeat("a", MaxAgentVersionLength),
	} {
		t.Run("valid_"+version, func(t *testing.T) {
			request := HelloRequest{
				SupportedVersions: versions,
				AgentVersion:      version,
			}

			if err := request.Validate(); err != nil {
				t.Fatal(err)
			}
		})
	}

	for _, version := range []string{
		"",
		"invalid version",
		"version\n",
		"\x00version",
		"äöü",
		strings.Repeat("a", MaxAgentVersionLength+1),
	} {
		t.Run("invalid_"+version, func(t *testing.T) {
			request := HelloRequest{
				SupportedVersions: versions,
				AgentVersion:      version,
			}

			if !errors.Is(
				request.Validate(),
				ErrInvalidMessage,
			) {
				t.Fatal("expected invalid agent version")
			}
		})
	}
}

func TestValidateSession(t *testing.T) {
	session := SessionRef{
		Version:   Version1,
		SessionID: uuid.New(),
	}

	runValidationTests(t, []validationCase{
		{
			name:    "valid session",
			message: session,
		},
		{
			name: "unsupported version",
			message: SessionRef{
				Version:   65535,
				SessionID: uuid.New(),
			},
			wantErr: ErrUnsupportedVersion,
		},
		{
			name: "missing session ID",
			message: SessionRef{
				Version: Version1,
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "valid heartbeat",
			message: HeartbeatRequest{
				Session: session,
			},
		},
		{
			name: "valid poll",
			message: PollRequest{
				Session: session,
			},
		},
	})
}

func TestValidateCommand(t *testing.T) {
	command := Command{
		ID:             uuid.New(),
		DeliveryID:     uuid.New(),
		Kind:           CommandNoop,
		LeaseExpiresAt: time.Now().Add(CommandLease),
	}

	unsupported := command
	unsupported.Kind = "shell"

	missingID := command
	missingID.ID = uuid.Nil

	missingDelivery := command
	missingDelivery.DeliveryID = uuid.Nil

	missingExpiration := command
	missingExpiration.LeaseExpiresAt = time.Time{}

	runValidationTests(t, []validationCase{
		{
			name:    "valid command",
			message: command,
		},
		{
			name:    "reject arbitrary shell command",
			message: unsupported,
			wantErr: ErrUnsupportedCommand,
		},
		{
			name:    "missing command ID",
			message: missingID,
			wantErr: ErrInvalidMessage,
		},
		{
			name:    "missing delivery ID",
			message: missingDelivery,
			wantErr: ErrInvalidMessage,
		},
		{
			name:    "missing expiration",
			message: missingExpiration,
			wantErr: ErrInvalidMessage,
		},
		{
			name:    "empty poll response",
			message: PollResponse{},
		},
		{
			name: "poll response with valid command",
			message: PollResponse{
				Command: &command,
			},
		},
		{
			name: "poll response with unsupported command",
			message: PollResponse{
				Command: &unsupported,
			},
			wantErr: ErrUnsupportedCommand,
		},
	})
}

func TestValidateCommandResult(t *testing.T) {
	base := CommandResultRequest{
		Session: SessionRef{
			Version:   Version1,
			SessionID: uuid.New(),
		},
		CommandID:  uuid.New(),
		DeliveryID: uuid.New(),
		Outcome:    CommandSucceeded,
	}

	tests := []struct {
		name    string
		outcome CommandOutcome
		code    CommandErrorCode
		wantErr error
	}{
		{
			name:    "successful command",
			outcome: CommandSucceeded,
		},
		{
			name:    "failed command",
			outcome: CommandFailed,
			code:    CommandErrorExecutionFailed,
		},
		{
			name:    "unsupported command",
			outcome: CommandFailed,
			code:    CommandErrorUnsupported,
		},
		{
			name:    "expired command",
			outcome: CommandFailed,
			code:    CommandErrorExpired,
		},
		{
			name:    "success with error",
			outcome: CommandSucceeded,
			code:    CommandErrorExecutionFailed,
			wantErr: ErrInvalidMessage,
		},
		{
			name:    "failure without error",
			outcome: CommandFailed,
			wantErr: ErrInvalidMessage,
		},
		{
			name:    "unknown error code",
			outcome: CommandFailed,
			code:    "arbitrary error message",
			wantErr: ErrInvalidMessage,
		},
		{
			name:    "unknown outcome",
			outcome: "unknown",
			wantErr: ErrInvalidMessage,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := base
			request.Outcome = tt.outcome
			request.ErrorCode = tt.code

			if err := request.Validate(); !errors.Is(
				err,
				tt.wantErr,
			) {
				t.Fatalf(
					"expected error %v, got %v",
					tt.wantErr,
					err,
				)
			}
		})
	}

	missingDelivery := base
	missingDelivery.DeliveryID = uuid.Nil

	if !errors.Is(
		missingDelivery.Validate(),
		ErrInvalidMessage,
	) {
		t.Fatal("expected missing delivery to be rejected")
	}
}

func TestValidateCredentialRotation(t *testing.T) {
	session := SessionRef{
		Version:   Version1,
		SessionID: uuid.New(),
	}

	runValidationTests(t, []validationCase{
		{
			name: "valid rotation",
			message: RotateCredentialRequest{
				Session: session,
				CSR:     []byte{1, 2, 3},
			},
		},
		{
			name: "missing CSR",
			message: RotateCredentialRequest{
				Session: session,
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "oversized CSR",
			message: RotateCredentialRequest{
				Session: session,
				CSR:     make([]byte, MaxCSRBytes+1),
			},
			wantErr: ErrInvalidMessage,
		},
		{
			name: "missing session",
			message: RotateCredentialRequest{
				CSR: []byte{1, 2, 3},
			},
			wantErr: ErrUnsupportedVersion,
		},
	})
}
