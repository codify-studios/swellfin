package audit

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

var ErrInvalidEvent = errors.New("invalid audit event")

type Service struct {
	client *ent.Client
}

func NewService(client *ent.Client) *Service {
	return &Service{
		client: client,
	}
}

func (s *Service) Record(
	ctx context.Context,
	event Event,
) error {
	if requestID := logging.RequestID(ctx); requestID != uuid.Nil {
		event.RequestID = requestID
	}

	if err := validateEvent(event); err != nil {
		return err
	}

	builder := s.client.AuditEvent.Create().
		SetActorType(event.ActorType).
		SetAction(string(event.Action)).
		SetResourceType(string(event.ResourceType)).
		SetOutcome(event.Outcome)

	if event.WorkspaceID != uuid.Nil {
		builder.SetWorkspaceID(event.WorkspaceID)
	}

	if event.ActorID != uuid.Nil {
		builder.SetActorID(event.ActorID)
	}

	if event.ResourceID != uuid.Nil {
		builder.SetResourceID(event.ResourceID)
	}

	if event.RequestID != uuid.Nil {
		builder.SetRequestID(event.RequestID)
	}

	if _, err := builder.Save(ctx); err != nil {
		return fmt.Errorf(
			"record audit event: %w",
			err,
		)
	}

	return nil
}

func validateEvent(event Event) error {
	switch event.Action {
	case ActionProjectCreated,
		ActionProjectUpdated,
		ActionProjectArchived,
		ActionProjectRestored,
		ActionProjectDeleted:

		if !validWorkspaceResourceEvent(
			event,
			ResourceProject,
		) {
			return fmt.Errorf(
				"%w: invalid project event",
				ErrInvalidEvent,
			)
		}

	case ActionEnvironmentCreated,
		ActionEnvironmentUpdated,
		ActionEnvironmentArchived,
		ActionEnvironmentRestored,
		ActionEnvironmentDeleted,
		ActionEnvironmentTargetBound,
		ActionEnvironmentTargetUnbound:

		if !validWorkspaceResourceEvent(
			event,
			ResourceEnvironment,
		) {
			return fmt.Errorf(
				"%w: invalid environment event",
				ErrInvalidEvent,
			)
		}

	case ActionTargetCreated,
		ActionTargetUpdated,
		ActionTargetArchived,
		ActionTargetRestored:

		if !validWorkspaceResourceEvent(
			event,
			ResourceTarget,
		) {
			return fmt.Errorf(
				"%w: invalid deployment target event",
				ErrInvalidEvent,
			)
		}

	case ActionSecretCreated,
		ActionSecretValueUpdated,
		ActionSecretDisabled,
		ActionSecretEnabled,
		ActionSecretDeleted:

		if !validWorkspaceResourceEvent(
			event,
			ResourceSecret,
		) || event.RequestID == uuid.Nil {
			return fmt.Errorf(
				"%w: invalid secret event",
				ErrInvalidEvent,
			)
		}

	case ActionSecretKeyRewrapped:
		validUser := validWorkspaceResourceEvent(
			event,
			ResourceSecretVersion,
		)

		validSystem := validSystemSecretKeyEvent(event)

		if (!validUser && !validSystem) ||
			event.RequestID == uuid.Nil {
			return fmt.Errorf(
				"%w: invalid secret key event",
				ErrInvalidEvent,
			)
		}

	case ActionAgentEnrollmentTokenCreated,
		ActionAgentEnrollmentTokenRevoked,
		ActionAgentEnrollmentTokenConsumed,
		ActionAgentEnrolled,
		ActionAgentRevoked,
		ActionAgentCredentialIssued,
		ActionAgentCredentialActivated,
		ActionAgentCredentialRevoked:

		if !validAgentEvent(event) {
			return fmt.Errorf(
				"%w: invalid agent event",
				ErrInvalidEvent,
			)
		}

	case ActionAuthLogin, ActionAuthLogout:
		if event.ActorType != auditevent.ActorTypeUser ||
			event.ActorID == uuid.Nil ||
			event.WorkspaceID != uuid.Nil ||
			event.ResourceType != ResourceUser ||
			event.ResourceID != event.ActorID ||
			event.Outcome != auditevent.OutcomeSuccess ||
			event.RequestID == uuid.Nil {
			return fmt.Errorf(
				"%w: invalid authentication event",
				ErrInvalidEvent,
			)
		}

	case ActionSetupCompleted:
		if event.ActorType != auditevent.ActorTypeSystem ||
			event.ActorID != uuid.Nil ||
			event.WorkspaceID == uuid.Nil ||
			event.ResourceType != ResourceUser ||
			event.ResourceID == uuid.Nil ||
			event.Outcome != auditevent.OutcomeSuccess ||
			event.RequestID == uuid.Nil {
			return fmt.Errorf(
				"%w: invalid setup event",
				ErrInvalidEvent,
			)
		}

	default:
		return fmt.Errorf(
			"%w: unsupported action",
			ErrInvalidEvent,
		)
	}

	return nil
}

func validWorkspaceResourceEvent(
	event Event,
	resourceType ResourceType,
) bool {
	return event.ActorType == auditevent.ActorTypeUser &&
		event.ActorID != uuid.Nil &&
		event.WorkspaceID != uuid.Nil &&
		event.ResourceType == resourceType &&
		event.ResourceID != uuid.Nil &&
		event.Outcome == auditevent.OutcomeSuccess
}

func validSystemSecretKeyEvent(event Event) bool {
	return event.ActorType == auditevent.ActorTypeSystem &&
		event.ActorID == uuid.Nil &&
		event.WorkspaceID != uuid.Nil &&
		event.ResourceType == ResourceSecretVersion &&
		event.ResourceID != uuid.Nil &&
		event.Outcome == auditevent.OutcomeSuccess
}

func validAgentEvent(event Event) bool {
	if event.WorkspaceID == uuid.Nil ||
		event.ResourceID == uuid.Nil ||
		event.RequestID == uuid.Nil ||
		event.Outcome != auditevent.OutcomeSuccess {
		return false
	}

	isUser := event.ActorType == auditevent.ActorTypeUser &&
		event.ActorID != uuid.Nil

	isSystem := event.ActorType == auditevent.ActorTypeSystem &&
		event.ActorID == uuid.Nil

	switch event.Action {
	case ActionAgentEnrollmentTokenCreated:
		return isUser &&
			event.ResourceType == ResourceAgentEnrollmentToken

	case ActionAgentEnrollmentTokenRevoked:
		return (isUser || isSystem) &&
			event.ResourceType == ResourceAgentEnrollmentToken

	case ActionAgentEnrollmentTokenConsumed:
		return isSystem &&
			event.ResourceType == ResourceAgentEnrollmentToken

	case ActionAgentEnrolled:
		return isSystem &&
			event.ResourceType == ResourceAgent

	case ActionAgentRevoked:
		return isUser &&
			event.ResourceType == ResourceAgent

	case ActionAgentCredentialIssued,
		ActionAgentCredentialActivated:
		return isSystem &&
			event.ResourceType == ResourceAgentCredential

	case ActionAgentCredentialRevoked:
		return (isUser || isSystem) &&
			event.ResourceType == ResourceAgentCredential

	default:
		return false
	}
}
