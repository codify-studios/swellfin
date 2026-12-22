package audit

import (
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

type Action string

const (
	ActionProjectCreated Action = "project.created"
)

type ResourceType string

const (
	ResourceProject ResourceType = "project"
)

type Event struct {
	WorkspaceID  uuid.UUID
	ActorType    auditevent.ActorType
	ActorID      uuid.UUID
	Action       Action
	ResourceType ResourceType
	ResourceID   uuid.UUID
	Outcome      auditevent.Outcome
	RequestID    uuid.UUID
}
