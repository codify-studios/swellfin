package audit

import (
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

type Action string

const (
	ActionProjectCreated  Action = "project.created"
	ActionProjectUpdated  Action = "project.updated"
	ActionProjectArchived Action = "project.archived"
	ActionProjectRestored Action = "project.restored"
	ActionProjectDeleted  Action = "project.deleted"

	ActionEnvironmentCreated  Action = "environment.created"
	ActionEnvironmentUpdated  Action = "environment.updated"
	ActionEnvironmentArchived Action = "environment.archived"
	ActionEnvironmentRestored Action = "environment.restored"
	ActionEnvironmentDeleted  Action = "environment.deleted"

	ActionAuthLogin      Action = "auth.login"
	ActionAuthLogout     Action = "auth.logout"
	ActionSetupCompleted Action = "setup.completed"
)

type ResourceType string

const (
	ResourceProject     ResourceType = "project"
	ResourceEnvironment ResourceType = "environment"
	ResourceUser        ResourceType = "user"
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
