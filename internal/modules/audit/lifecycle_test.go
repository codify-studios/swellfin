package audit

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

func TestValidateProjectLifecycleEvents(t *testing.T) {
	actions := []Action{
		ActionProjectArchived,
		ActionProjectRestored,
	}

	for _, action := range actions {
		t.Run(string(action), func(t *testing.T) {
			t.Run("accepts valid event", func(t *testing.T) {
				event := validProjectEvent()
				event.Action = action

				if err := validateEvent(event); err != nil {
					t.Fatal(err)
				}
			})

			t.Run("allows missing request ID", func(t *testing.T) {
				event := validProjectEvent()
				event.Action = action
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
					name: "missing workspace",
					mutate: func(event *Event) {
						event.WorkspaceID = uuid.Nil
					},
				},
				{
					name: "missing actor",
					mutate: func(event *Event) {
						event.ActorID = uuid.Nil
					},
				},
				{
					name: "missing resource",
					mutate: func(event *Event) {
						event.ResourceID = uuid.Nil
					},
				},
				{
					name: "invalid actor type",
					mutate: func(event *Event) {
						event.ActorType = auditevent.ActorTypeSystem
					},
				},
				{
					name: "invalid resource type",
					mutate: func(event *Event) {
						event.ResourceType = ResourceUser
					},
				},
				{
					name: "invalid outcome",
					mutate: func(event *Event) {
						event.Outcome = auditevent.OutcomeFailure
					},
				},
			}

			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					event := validProjectEvent()
					event.Action = action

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
