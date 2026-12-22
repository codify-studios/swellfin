package audit

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

func validProjectEvent() Event {
	return Event{
		WorkspaceID:  uuid.New(),
		ActorType:    auditevent.ActorTypeUser,
		ActorID:      uuid.New(),
		Action:       ActionProjectCreated,
		ResourceType: ResourceProject,
		ResourceID:   uuid.New(),
		Outcome:      auditevent.OutcomeSuccess,
		RequestID:    uuid.New(),
	}
}

func TestValidateEvent(t *testing.T) {
	t.Run("accepts valid project event", func(t *testing.T) {
		err := validateEvent(validProjectEvent())
		if err != nil {
			t.Fatal(err)
		}
	})

	tests := []struct {
		name   string
		mutate func(*Event)
	}{
		{
			name: "unsupported action",
			mutate: func(event *Event) {
				event.Action = Action("unknown")
			},
		},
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
				event.ResourceType = ResourceType("unknown")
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

func TestAuditService(t *testing.T) {
	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	tx, err := store.Client.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := tx.Rollback(); err != nil {
			t.Errorf("rollback failed: %v", err)
		}
	}()

	client := tx.Client()
	service := NewService(client)

	t.Run("persists audit event", func(t *testing.T) {
		event := validProjectEvent()

		if err := service.Record(ctx, event); err != nil {
			t.Fatal(err)
		}

		record, err := client.AuditEvent.Query().
			Where(
				auditevent.ResourceIDEQ(event.ResourceID),
			).
			Only(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if record.WorkspaceID == nil ||
			*record.WorkspaceID != event.WorkspaceID ||
			record.ActorID == nil ||
			*record.ActorID != event.ActorID ||
			record.ActorType != event.ActorType ||
			record.Action != string(event.Action) ||
			record.ResourceType != string(event.ResourceType) ||
			record.ResourceID == nil ||
			*record.ResourceID != event.ResourceID ||
			record.Outcome != event.Outcome ||
			record.RequestID == nil ||
			*record.RequestID != event.RequestID ||
			record.CreatedAt.IsZero() {
			t.Errorf("unexpected audit event: %+v", record)
		}
	})

	t.Run("allows missing request ID", func(t *testing.T) {
		event := validProjectEvent()
		event.RequestID = uuid.Nil

		if err := service.Record(ctx, event); err != nil {
			t.Fatal(err)
		}

		record, err := client.AuditEvent.Query().
			Where(
				auditevent.ResourceIDEQ(event.ResourceID),
			).
			Only(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if record.RequestID != nil {
			t.Error("expected empty request ID")
		}
	})

	t.Run("does not persist invalid events", func(t *testing.T) {
		event := validProjectEvent()
		event.ActorID = uuid.Nil

		err := service.Record(ctx, event)

		if !errors.Is(err, ErrInvalidEvent) {
			t.Fatalf("expected invalid audit event, got %v", err)
		}

		exists, err := client.AuditEvent.Query().
			Where(
				auditevent.ResourceIDEQ(event.ResourceID),
			).
			Exist(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if exists {
			t.Error("invalid audit event was persisted")
		}
	})
}
