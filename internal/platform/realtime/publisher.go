package realtime

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"
)

type WorkspaceEventType string

const (
	EventProjectCreated  WorkspaceEventType = "project.created"
	EventProjectUpdated  WorkspaceEventType = "project.updated"
	EventProjectArchived WorkspaceEventType = "project.archived"
	EventProjectRestored WorkspaceEventType = "project.restored"
	EventProjectDeleted  WorkspaceEventType = "project.deleted"

	EventEnvironmentCreated  WorkspaceEventType = "environment.created"
	EventEnvironmentUpdated  WorkspaceEventType = "environment.updated"
	EventEnvironmentArchived WorkspaceEventType = "environment.archived"
	EventEnvironmentRestored WorkspaceEventType = "environment.restored"
	EventEnvironmentDeleted  WorkspaceEventType = "environment.deleted"

	EventTargetCreated  WorkspaceEventType = "target.created"
	EventTargetUpdated  WorkspaceEventType = "target.updated"
	EventTargetArchived WorkspaceEventType = "target.archived"
	EventTargetRestored WorkspaceEventType = "target.restored"

	EventEnvironmentTargetBound   WorkspaceEventType = "environment.target.bound"
	EventEnvironmentTargetUnbound WorkspaceEventType = "environment.target.unbound"
)

var ErrUnsupportedWorkspaceEvent = errors.New(
	"unsupported workspace event",
)

type WorkspaceEvent struct {
	Type WorkspaceEventType `json:"type"`
}

type Publisher struct {
	node *centrifuge.Node
}

func NewPublisher(node *centrifuge.Node) *Publisher {
	return &Publisher{
		node: node,
	}
}

func (p *Publisher) PublishWorkspaceEvent(
	workspaceID uuid.UUID,
	eventType WorkspaceEventType,
) error {
	if workspaceID == uuid.Nil {
		return ErrInvalidWorkspaceChannel
	}

	switch eventType {
	case EventProjectCreated,
		EventProjectUpdated,
		EventProjectArchived,
		EventProjectRestored,
		EventProjectDeleted,
		EventEnvironmentCreated,
		EventEnvironmentUpdated,
		EventEnvironmentArchived,
		EventEnvironmentRestored,
		EventEnvironmentDeleted,
		EventTargetCreated,
		EventTargetUpdated,
		EventTargetArchived,
		EventTargetRestored,
		EventEnvironmentTargetBound,
		EventEnvironmentTargetUnbound:

	default:
		return ErrUnsupportedWorkspaceEvent
	}

	data, err := json.Marshal(WorkspaceEvent{
		Type: eventType,
	})
	if err != nil {
		return fmt.Errorf(
			"encode workspace event: %w",
			err,
		)
	}

	_, err = p.node.Publish(
		WorkspaceChannel(workspaceID),
		data,
	)
	if err != nil {
		return fmt.Errorf(
			"publish workspace event: %w",
			err,
		)
	}

	return nil
}
