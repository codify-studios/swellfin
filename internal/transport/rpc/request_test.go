package rpc

import (
	"errors"
	"strings"
	"testing"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"
)

func TestDecodeRequest(t *testing.T) {
	workspaceID := uuid.New()

	validJSON := `{"workspaceId":"` +
		workspaceID.String() + `"}`

	t.Run("decodes valid request", func(t *testing.T) {
		result, err := decodeRequest[listProjectsRequest](
			[]byte(validJSON),
		)
		if err != nil {
			t.Fatal(err)
		}

		if result.WorkspaceID != workspaceID {
			t.Errorf(
				"expected %s, got %s",
				workspaceID,
				result.WorkspaceID,
			)
		}
	})

	tests := []struct {
		name string
		data string
	}{
		{
			name: "empty request",
			data: "",
		},
		{
			name: "null request",
			data: "null",
		},
		{
			name: "malformed JSON",
			data: `{"workspaceId":`,
		},
		{
			name: "invalid UUID",
			data: `{"workspaceId":"invalid"}`,
		},
		{
			name: "unknown field",
			data: `{"unknown":true}`,
		},
		{
			name: "rejects client supplied user ID",
			data: `{"userId":"` +
				uuid.NewString() + `"}`,
		},
		{
			name: "multiple JSON objects",
			data: validJSON + `{}`,
		},
		{
			name: "invalid trailing data",
			data: validJSON + `invalid`,
		},
		{
			name: "invalid UTF-8",
			data: "\xff",
		},
		{
			name: "oversized request",
			data: strings.Repeat(
				" ",
				maxRPCRequestBytes+1,
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := decodeRequest[listProjectsRequest](
				[]byte(tt.data),
			)

			if !errors.Is(err, centrifuge.ErrorBadRequest) {
				t.Errorf(
					"expected bad request, got %v",
					err,
				)
			}
		})
	}
}
