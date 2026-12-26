package audit

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

func TestValidateAgentEvents(t *testing.T) {
	tests := []struct {
		action      Action
		resource    ResourceType
		allowUser   bool
		allowSystem bool
	}{
		{
			action:    ActionAgentEnrollmentTokenCreated,
			resource:  ResourceAgentEnrollmentToken,
			allowUser: true,
		},
		{
			action:      ActionAgentEnrollmentTokenRevoked,
			resource:    ResourceAgentEnrollmentToken,
			allowUser:   true,
			allowSystem: true,
		},
		{
			action:      ActionAgentEnrollmentTokenConsumed,
			resource:    ResourceAgentEnrollmentToken,
			allowSystem: true,
		},
		{
			action:      ActionAgentEnrolled,
			resource:    ResourceAgent,
			allowSystem: true,
		},
		{
			action:    ActionAgentRevoked,
			resource:  ResourceAgent,
			allowUser: true,
		},
		{
			action:      ActionAgentCredentialIssued,
			resource:    ResourceAgentCredential,
			allowSystem: true,
		},
		{
			action:      ActionAgentCredentialActivated,
			resource:    ResourceAgentCredential,
			allowSystem: true,
		},
		{
			action:      ActionAgentCredentialRevoked,
			resource:    ResourceAgentCredential,
			allowUser:   true,
			allowSystem: true,
		},
	}

	for _, test := range tests {
		t.Run(string(test.action), func(t *testing.T) {
			event := Event{
				WorkspaceID:  uuid.New(),
				Action:       test.action,
				ResourceType: test.resource,
				ResourceID:   uuid.New(),
				Outcome:      auditevent.OutcomeSuccess,
				RequestID:    uuid.New(),
			}

			actors := []struct {
				name      string
				actorType auditevent.ActorType
				actorID   uuid.UUID
				allowed   bool
			}{
				{
					name:      "user",
					actorType: auditevent.ActorTypeUser,
					actorID:   uuid.New(),
					allowed:   test.allowUser,
				},
				{
					name:      "system",
					actorType: auditevent.ActorTypeSystem,
					allowed:   test.allowSystem,
				},
				{
					name:      "user_without_actor_id",
					actorType: auditevent.ActorTypeUser,
				},
				{
					name:      "system_with_actor_id",
					actorType: auditevent.ActorTypeSystem,
					actorID:   uuid.New(),
				},
				{
					name:      "unknown_actor_type",
					actorType: auditevent.ActorType("unknown"),
					actorID:   uuid.New(),
				},
			}

			for _, actor := range actors {
				t.Run(actor.name, func(t *testing.T) {
					candidate := event
					candidate.ActorType = actor.actorType
					candidate.ActorID = actor.actorID

					err := validateEvent(candidate)

					if actor.allowed {
						if err != nil {
							t.Fatal(err)
						}

						testInvalidAgentEventFields(
							t,
							candidate,
						)

						return
					}

					if !errors.Is(err, ErrInvalidEvent) {
						t.Fatalf(
							"expected invalid audit event, got %v",
							err,
						)
					}
				})
			}
		})
	}
}

func testInvalidAgentEventFields(
	t *testing.T,
	event Event,
) {
	t.Helper()

	tests := []struct {
		name   string
		mutate func(*Event)
	}{
		{
			name: "missing_workspace",
			mutate: func(event *Event) {
				event.WorkspaceID = uuid.Nil
			},
		},
		{
			name: "missing_resource",
			mutate: func(event *Event) {
				event.ResourceID = uuid.Nil
			},
		},
		{
			name: "wrong_resource_type",
			mutate: func(event *Event) {
				event.ResourceType = ResourceProject
			},
		},
		{
			name: "missing_request_id",
			mutate: func(event *Event) {
				event.RequestID = uuid.Nil
			},
		},
		{
			name: "denied_outcome",
			mutate: func(event *Event) {
				event.Outcome = auditevent.OutcomeDenied
			},
		},
		{
			name: "failed_outcome",
			mutate: func(event *Event) {
				event.Outcome = auditevent.OutcomeFailure
			},
		},
		{
			name: "unsupported_action",
			mutate: func(event *Event) {
				event.Action = Action("agent.unknown")
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := event

			test.mutate(&candidate)

			err := validateEvent(candidate)

			if !errors.Is(err, ErrInvalidEvent) {
				t.Fatalf(
					"expected invalid audit event, got %v",
					err,
				)
			}
		})
	}
}
