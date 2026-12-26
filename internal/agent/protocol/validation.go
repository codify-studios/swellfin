package protocol

import (
	"errors"
	"regexp"

	"github.com/google/uuid"
)

var (
	ErrInvalidMessage = errors.New(
		"invalid agent protocol message",
	)

	ErrUnsupportedCommand = errors.New(
		"unsupported agent command",
	)
)

var agentVersionPattern = regexp.MustCompile(
	`^[A-Za-z0-9][A-Za-z0-9._+-]*$`,
)

func validateCSR(csr []byte) error {
	if len(csr) == 0 || len(csr) > MaxCSRBytes {
		return ErrInvalidMessage
	}

	return nil
}

func (i Identity) Validate() error {
	if i.AgentID == uuid.Nil ||
		i.WorkspaceID == uuid.Nil ||
		i.TargetID == uuid.Nil {
		return ErrInvalidMessage
	}

	return nil
}

func (c Credential) Validate() error {
	if c.ID == uuid.Nil ||
		c.ExpiresAt.IsZero() {
		return ErrInvalidMessage
	}

	if len(c.CertificateChain) == 0 ||
		len(c.CertificateChain) > MaxCertificateChainLength {
		return ErrInvalidMessage
	}

	for _, certificate := range c.CertificateChain {
		if len(certificate) == 0 ||
			len(certificate) > MaxCertificateBytes {
			return ErrInvalidMessage
		}
	}

	return nil
}

func (r EnrollmentRequest) Validate() error {
	if _, err := NegotiateVersion(r.SupportedVersions); err != nil {
		return err
	}

	return validateCSR(r.CSR)
}

func (r EnrollmentResponse) Validate() error {
	if !IsSupportedVersion(r.Version) {
		return ErrUnsupportedVersion
	}

	if err := r.Identity.Validate(); err != nil {
		return err
	}

	return r.Credential.Validate()
}

func (r HelloRequest) Validate() error {
	if _, err := NegotiateVersion(r.SupportedVersions); err != nil {
		return err
	}

	if len(r.AgentVersion) == 0 ||
		len(r.AgentVersion) > MaxAgentVersionLength ||
		!agentVersionPattern.MatchString(r.AgentVersion) {
		return ErrInvalidMessage
	}

	return nil
}

func (r HelloResponse) Validate() error {
	if !IsSupportedVersion(r.Version) {
		return ErrUnsupportedVersion
	}

	if r.SessionID == uuid.Nil ||
		r.HeartbeatIntervalSeconds < 1 ||
		r.HeartbeatIntervalSeconds > 60 {
		return ErrInvalidMessage
	}

	return r.Identity.Validate()
}

func (s SessionRef) Validate() error {
	if !IsSupportedVersion(s.Version) {
		return ErrUnsupportedVersion
	}

	if s.SessionID == uuid.Nil {
		return ErrInvalidMessage
	}

	return nil
}

func (r HeartbeatRequest) Validate() error {
	return r.Session.Validate()
}

func (r HeartbeatResponse) Validate() error {
	if r.ServerTime.IsZero() {
		return ErrInvalidMessage
	}

	return nil
}

func (r PollRequest) Validate() error {
	return r.Session.Validate()
}

func (r PollResponse) Validate() error {
	if r.Command == nil {
		return nil
	}

	return r.Command.Validate()
}

func (c Command) Validate() error {
	if c.ID == uuid.Nil ||
		c.DeliveryID == uuid.Nil ||
		c.LeaseExpiresAt.IsZero() {
		return ErrInvalidMessage
	}

	switch c.Kind {
	case CommandNoop:
		return nil

	default:
		return ErrUnsupportedCommand
	}
}

func (r CommandResultRequest) Validate() error {
	if err := r.Session.Validate(); err != nil {
		return err
	}

	if r.CommandID == uuid.Nil ||
		r.DeliveryID == uuid.Nil {
		return ErrInvalidMessage
	}

	switch r.Outcome {
	case CommandSucceeded:
		if r.ErrorCode != CommandErrorNone {
			return ErrInvalidMessage
		}

	case CommandFailed:
		switch r.ErrorCode {
		case CommandErrorExecutionFailed,
			CommandErrorUnsupported,
			CommandErrorExpired:
		default:
			return ErrInvalidMessage
		}

	default:
		return ErrInvalidMessage
	}

	return nil
}

func (r RotateCredentialRequest) Validate() error {
	if err := r.Session.Validate(); err != nil {
		return err
	}

	return validateCSR(r.CSR)
}

func (r RotateCredentialResponse) Validate() error {
	return r.Credential.Validate()
}
