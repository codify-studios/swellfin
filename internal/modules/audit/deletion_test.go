package audit

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

func TestValidateProjectDeletedEvent(t *testing.T) {
	validEvent := Event{
		WorkspaceID:  uuid.New(),
		ActorType:    auditevent.ActorTypeUser,
		ActorID:      uuid.New(),
		Action:       ActionProjectDeleted,
		ResourceType: ResourceProject,
		ResourceID:   uuid.New(),
		Outcome:      auditevent.OutcomeSuccess,
		RequestID:    uuid.New(),
	}

	t.Run("accepts valid deletion event", func(t *testing.T) {
		if err := validateEvent(validEvent); err != nil {
			t.Fatalf(
				"expected valid project deletion event, got %v",
				err,
			)
		}
	})

	t.Run("allows missing request ID", func(t *testing.T) {
		event := validEvent
		event.RequestID = uuid.Nil

		if err := validateEvent(event); err != nil {
			t.Fatalf(
				"expected valid deletion event without request ID, got %v",
				err,
			)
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
					"expected invalid audit event, got %v",
					err,
				)
			}
		})
	}
}
