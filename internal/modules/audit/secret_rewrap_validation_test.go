package audit

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

func TestValidateSystemSecretRewrapEvent(t *testing.T) {
	valid := Event{
		WorkspaceID:  uuid.New(),
		ActorType:    auditevent.ActorTypeSystem,
		Action:       ActionSecretKeyRewrapped,
		ResourceType: ResourceSecretVersion,
		ResourceID:   uuid.New(),
		Outcome:      auditevent.OutcomeSuccess,
		RequestID:    uuid.New(),
	}

	if err := validateEvent(valid); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		mutate func(*Event)
	}{
		{
			"system actor with user ID",
			func(e *Event) {
				e.ActorID = uuid.New()
			},
		},
		{
			"missing workspace",
			func(e *Event) {
				e.WorkspaceID = uuid.Nil
			},
		},
		{
			"missing request ID",
			func(e *Event) {
				e.RequestID = uuid.Nil
			},
		},
		{
			"missing resource",
			func(e *Event) {
				e.ResourceID = uuid.Nil
			},
		},
		{
			"wrong resource type",
			func(e *Event) {
				e.ResourceType = ResourceSecret
			},
		},
		{
			"invalid outcome",
			func(e *Event) {
				e.Outcome = ""
			},
		},
		{
			"system cannot create ordinary secret",
			func(e *Event) {
				e.Action = ActionSecretCreated
				e.ResourceType = ResourceSecret
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := valid
			tt.mutate(&event)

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
