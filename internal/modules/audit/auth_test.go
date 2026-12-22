package audit

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

func validAuthenticationEvent(action Action) Event {
	userID := uuid.New()

	return Event{
		ActorType:    auditevent.ActorTypeUser,
		ActorID:      userID,
		Action:       action,
		ResourceType: ResourceUser,
		ResourceID:   userID,
		Outcome:      auditevent.OutcomeSuccess,
		RequestID:    uuid.New(),
	}
}

func validSetupEvent() Event {
	return Event{
		WorkspaceID:  uuid.New(),
		ActorType:    auditevent.ActorTypeSystem,
		Action:       ActionSetupCompleted,
		ResourceType: ResourceUser,
		ResourceID:   uuid.New(),
		Outcome:      auditevent.OutcomeSuccess,
		RequestID:    uuid.New(),
	}
}

func TestValidateAuthenticationEvents(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Event)
	}{
		{
			name: "missing actor",
			mutate: func(event *Event) {
				event.ActorID = uuid.Nil
			},
		},
		{
			name: "invalid actor type",
			mutate: func(event *Event) {
				event.ActorType = auditevent.ActorTypeSystem
			},
		},
		{
			name: "unexpected workspace",
			mutate: func(event *Event) {
				event.WorkspaceID = uuid.New()
			},
		},
		{
			name: "invalid resource type",
			mutate: func(event *Event) {
				event.ResourceType = ResourceProject
			},
		},
		{
			name: "missing resource",
			mutate: func(event *Event) {
				event.ResourceID = uuid.Nil
			},
		},
		{
			name: "mismatched resource",
			mutate: func(event *Event) {
				event.ResourceID = uuid.New()
			},
		},
		{
			name: "invalid outcome",
			mutate: func(event *Event) {
				event.Outcome = auditevent.OutcomeFailure
			},
		},
		{
			name: "missing request ID",
			mutate: func(event *Event) {
				event.RequestID = uuid.Nil
			},
		},
	}

	for _, action := range []Action{
		ActionAuthLogin,
		ActionAuthLogout,
	} {
		t.Run(string(action), func(t *testing.T) {
			t.Run("accepts valid event", func(t *testing.T) {
				if err := validateEvent(
					validAuthenticationEvent(action),
				); err != nil {
					t.Fatal(err)
				}
			})

			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					event := validAuthenticationEvent(action)
					test.mutate(&event)

					err := validateEvent(event)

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

func TestValidateSetupEvent(t *testing.T) {
	t.Run("accepts valid event", func(t *testing.T) {
		if err := validateEvent(validSetupEvent()); err != nil {
			t.Fatal(err)
		}
	})

	tests := []struct {
		name   string
		mutate func(*Event)
	}{
		{
			name: "invalid actor type",
			mutate: func(event *Event) {
				event.ActorType = auditevent.ActorTypeUser
			},
		},
		{
			name: "unexpected actor ID",
			mutate: func(event *Event) {
				event.ActorID = uuid.New()
			},
		},
		{
			name: "missing workspace",
			mutate: func(event *Event) {
				event.WorkspaceID = uuid.Nil
			},
		},
		{
			name: "invalid resource type",
			mutate: func(event *Event) {
				event.ResourceType = ResourceProject
			},
		},
		{
			name: "missing resource",
			mutate: func(event *Event) {
				event.ResourceID = uuid.Nil
			},
		},
		{
			name: "invalid outcome",
			mutate: func(event *Event) {
				event.Outcome = auditevent.OutcomeFailure
			},
		},
		{
			name: "missing request ID",
			mutate: func(event *Event) {
				event.RequestID = uuid.Nil
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			event := validSetupEvent()
			test.mutate(&event)

			err := validateEvent(event)

			if !errors.Is(err, ErrInvalidEvent) {
				t.Fatalf(
					"expected invalid audit event, got %v",
					err,
				)
			}
		})
	}
}
