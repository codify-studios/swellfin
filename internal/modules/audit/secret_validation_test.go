package audit

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

func TestValidateSecretAuditEvents(t *testing.T) {
	tests := []struct {
		action   Action
		resource ResourceType
	}{
		{
			ActionSecretCreated,
			ResourceSecret,
		},
		{
			ActionSecretValueUpdated,
			ResourceSecret,
		},
		{
			ActionSecretDisabled,
			ResourceSecret,
		},
		{
			ActionSecretEnabled,
			ResourceSecret,
		},
		{
			ActionSecretKeyRewrapped,
			ResourceSecretVersion,
		},
	}

	for _, tt := range tests {
		t.Run(string(tt.action), func(t *testing.T) {
			valid := Event{
				WorkspaceID:  uuid.New(),
				ActorType:    auditevent.ActorTypeUser,
				ActorID:      uuid.New(),
				Action:       tt.action,
				ResourceType: tt.resource,
				ResourceID:   uuid.New(),
				Outcome:      auditevent.OutcomeSuccess,
				RequestID:    uuid.New(),
			}

			if err := validateEvent(valid); err != nil {
				t.Fatalf(
					"valid audit event rejected: %v",
					err,
				)
			}

			invalid := []struct {
				name   string
				mutate func(*Event)
			}{
				{
					"missing workspace",
					func(e *Event) {
						e.WorkspaceID = uuid.Nil
					},
				},
				{
					"missing actor",
					func(e *Event) {
						e.ActorID = uuid.Nil
					},
				},
				{
					"missing resource",
					func(e *Event) {
						e.ResourceID = uuid.Nil
					},
				},
				{
					"missing request ID",
					func(e *Event) {
						e.RequestID = uuid.Nil
					},
				},
				{
					"wrong resource type",
					func(e *Event) {
						e.ResourceType = ResourceProject
					},
				},
				{
					"system actor",
					func(e *Event) {
						e.ActorType = auditevent.ActorTypeSystem
					},
				},
				{
					"invalid outcome",
					func(e *Event) {
						e.Outcome = ""
					},
				},
			}

			for _, test := range invalid {
				t.Run(test.name, func(t *testing.T) {
					event := valid

					test.mutate(&event)

					err := validateEvent(event)

					if !errors.Is(err, ErrInvalidEvent) {
						t.Fatalf(
							"expected ErrInvalidEvent, got %v",
							err,
						)
					}
				})
			}
		})
	}
}

func TestSecretAuditResourceBoundaries(t *testing.T) {
	event := Event{
		WorkspaceID:  uuid.New(),
		ActorType:    auditevent.ActorTypeUser,
		ActorID:      uuid.New(),
		Action:       ActionSecretKeyRewrapped,
		ResourceType: ResourceSecret,
		ResourceID:   uuid.New(),
		Outcome:      auditevent.OutcomeSuccess,
		RequestID:    uuid.New(),
	}

	if err := validateEvent(event); !errors.Is(
		err,
		ErrInvalidEvent,
	) {
		t.Fatal(
			"key rewrap must reference a secret version",
		)
	}

	event.Action = ActionSecretCreated
	event.ResourceType = ResourceSecretVersion

	if err := validateEvent(event); !errors.Is(
		err,
		ErrInvalidEvent,
	) {
		t.Fatal(
			"secret creation must reference the secret",
		)
	}
}
