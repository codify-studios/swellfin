package realtime

import (
	"errors"
	"strings"

	"github.com/google/uuid"
)

const workspaceChannelPrefix = "workspace:"

var ErrInvalidWorkspaceChannel = errors.New(
	"invalid workspace channel",
)

func WorkspaceChannel(workspaceID uuid.UUID) string {
	return workspaceChannelPrefix + workspaceID.String()
}

func ParseWorkspaceChannel(channel string) (uuid.UUID, error) {
	value, ok := strings.CutPrefix(
		channel,
		workspaceChannelPrefix,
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
