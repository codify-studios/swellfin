package realtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestWorkspaceChannel(t *testing.T) {
	workspaceID := uuid.New()

	channel := WorkspaceChannel(workspaceID)

	expected := "workspace:" + workspaceID.String()

	if channel != expected {
		t.Errorf(
			"expected %q, got %q",
			expected,
			channel,
		)
	}
}

func TestParseWorkspaceChannel(t *testing.T) {
	workspaceID := uuid.MustParse(
		"ad00a154-fc15-4cec-87ec-9082ccb53a81",
	)

	t.Run("accepts valid workspace channel", func(t *testing.T) {
		result, err := ParseWorkspaceChannel(
			WorkspaceChannel(workspaceID),
		)
		if err != nil {
			t.Fatal(err)
		}

		if result != workspaceID {
			t.Errorf(
				"expected %s, got %s",
				workspaceID,
				result,
			)
		}
	})

	tests := []struct {
		name    string
		channel string
	}{
		{
			name:    "empty channel",
			channel: "",
		},
		{
			name:    "unknown channel type",
			channel: "project:" + workspaceID.String(),
		},
		{
			name:    "wildcard",
			channel: "workspace:*",
		},
		{
			name:    "missing UUID",
			channel: "workspace:",
		},
		{
			name:    "invalid UUID",
			channel: "workspace:invalid",
		},
		{
			name:    "nil UUID",
			channel: WorkspaceChannel(uuid.Nil),
		},
		{
			name: "uppercase UUID",
			channel: "workspace:" +
				strings.ToUpper(workspaceID.String()),
		},
		{
			name: "additional channel suffix",
			channel: WorkspaceChannel(workspaceID) +
				":projects",
		},
		{
			name: "leading whitespace",
			channel: " " +
				WorkspaceChannel(workspaceID),
		},
		{
			name: "trailing whitespace",
			channel: WorkspaceChannel(workspaceID) +
				" ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ParseWorkspaceChannel(
				tt.channel,
			)

			if !errors.Is(err, ErrInvalidWorkspaceChannel) {
				t.Errorf(
					"expected invalid workspace channel, got %v",
					err,
				)
			}

			if result != uuid.Nil {
				t.Errorf(
					"expected nil UUID, got %s",
					result,
				)
			}
		})
	}
}
