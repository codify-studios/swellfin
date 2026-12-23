package audit

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

func TestValidateEnvironmentEvents(t *testing.T) {
	actions := []Action{
		ActionEnvironmentCreated,
		ActionEnvironmentUpdated,
		ActionEnvironmentArchived,
		ActionEnvironmentRestored,
		ActionEnvironmentDeleted,
	}

	for _, action := range actions {
		t.Run(string(action), func(t *testing.T) {
			validEvent := Event{
				WorkspaceID:  uuid.New(),
				ActorType:    auditevent.ActorTypeUser,
				ActorID:      uuid.New(),
				Action:       action,
				ResourceType: ResourceEnvironment,
				ResourceID:   uuid.New(),
				Outcome:      auditevent.OutcomeSuccess,
				RequestID:    uuid.New(),
			}

			t.Run("accepts_valid_event", func(t *testing.T) {
				if err := validateEvent(validEvent); err != nil {
					t.Fatal(err)
				}
			})

			t.Run("allows_missing_request_ID", func(t *testing.T) {
				event := validEvent
				event.RequestID = uuid.Nil

				if err := validateEvent(event); err != nil {
					t.Fatal(err)
				}
			})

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
					name: "missing_actor",
					mutate: func(event *Event) {
						event.ActorID = uuid.Nil
					},
				},
				{
					name: "missing_resource",
					mutate: func(event *Event) {
						event.ResourceID = uuid.Nil
					},
				},
				{
					name: "invalid_actor_type",
					mutate: func(event *Event) {
						event.ActorType = auditevent.ActorTypeSystem
					},
				},
				{
					name: "invalid_resource_type",
					mutate: func(event *Event) {
						event.ResourceType = ResourceProject
					},
				},
				{
					name: "invalid_outcome",
					mutate: func(event *Event) {
						event.Outcome = auditevent.Outcome("invalid")
					},
				},
			}

			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					event := validEvent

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
