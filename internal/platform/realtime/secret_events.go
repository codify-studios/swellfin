package realtime

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const secretChannelPrefix = "workspace-secrets:"

func SecretChannel(workspaceID uuid.UUID) string {
	return secretChannelPrefix + workspaceID.String()
}

func ParseSecretChannel(channel string) (uuid.UUID, error) {
	value, ok := strings.CutPrefix(
		channel,
		secretChannelPrefix,
	)

	if !ok || len(value) != 36 {
		return uuid.Nil, ErrInvalidWorkspaceChannel
	}

	workspaceID, err := uuid.Parse(value)

	if err != nil ||
		workspaceID == uuid.Nil ||
		workspaceID.String() != value {
		return uuid.Nil, ErrInvalidWorkspaceChannel
	}

	return workspaceID, nil
}

func (p *Publisher) PublishSecretChanged(
	workspaceID uuid.UUID,
) error {
	if workspaceID == uuid.Nil {
		return ErrInvalidWorkspaceChannel
	}

	_, err := p.node.Publish(
		SecretChannel(workspaceID),
		[]byte(`{"type":"secret.changed"}`),
	)
	if err != nil {
		return fmt.Errorf(
			"publish secret notification: %w",
			err,
		)
	}

	return nil
}
