package rpc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/secrets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

func TestSecretRPCRequestValidation(t *testing.T) {
	workspaceID := uuid.New()
	projectID := uuid.New()
	environmentID := uuid.New()

	tests := []struct {
		name      string
		data      string
		scopeType secrets.ScopeType
		valid     bool
	}{
		{
			name: "workspace scope",
			data: fmt.Sprintf(
				`{"workspaceId":"%s"}`,
				workspaceID,
			),
			scopeType: secrets.ScopeWorkspace,
			valid:     true,
		},
		{
			name: "project scope",
			data: fmt.Sprintf(
				`{"workspaceId":"%s","projectId":"%s"}`,
				workspaceID,
				projectID,
			),
			scopeType: secrets.ScopeProject,
			valid:     true,
		},
		{
			name: "environment scope",
			data: fmt.Sprintf(
				`{"workspaceId":"%s","projectId":"%s","environmentId":"%s"}`,
				workspaceID,
				projectID,
				environmentID,
			),
			scopeType: secrets.ScopeEnvironment,
			valid:     true,
		},
		{
			name: "missing environment parent",
			data: fmt.Sprintf(
				`{"workspaceId":"%s","environmentId":"%s"}`,
				workspaceID,
				environmentID,
			),
		},
		{
			name: "missing workspace",
			data: fmt.Sprintf(
				`{"projectId":"%s"}`,
				projectID,
			),
		},
		{
			name: "invalid UUID",
			data: `{"workspaceId":"invalid"}`,
		},
		{
			name: "null workspace",
			data: `{"workspaceId":null}`,
		},
		{
			name: "client supplied actor",
			data: fmt.Sprintf(
				`{"workspaceId":"%s","userId":"%s"}`,
				workspaceID,
				uuid.New(),
			),
		},
		{
			name: "unexpected secret value",
			data: fmt.Sprintf(
				`{"workspaceId":"%s","valueBase64":"YQ=="}`,
				workspaceID,
			),
		},
		{
			name: "trailing JSON",
			data: fmt.Sprintf(
				`{"workspaceId":"%s"} {}`,
				workspaceID,
			),
		},
		{
			name: "malformed JSON",
			data: `{"workspaceId":`,
		},
		{
			name: "empty object",
			data: `{}`,
		},
		{
			name: "null request",
			data: `null`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input, err := decodeRequest[secretScopeRequest](
				[]byte(tt.data),
			)

			var scope secrets.Scope

			if err == nil {
				scope, err = input.scope()
			}

			if tt.valid {
				if err != nil {
					t.Fatal(err)
				}

				if scope.Type() != tt.scopeType {
					t.Fatal("unexpected secret scope")
				}

				return
			}

			if !errors.Is(err, centrifuge.ErrorBadRequest) {
				t.Fatalf(
					"expected bad request, got %v",
					err,
				)
			}
		})
	}

	t.Run("missing secret ID", func(t *testing.T) {
		input := secretLookupRequest{
			secretScopeRequest: secretScopeRequest{
				WorkspaceID: workspaceID,
			},
		}

		_, err := input.validate()

		if !errors.Is(err, centrifuge.ErrorBadRequest) {
			t.Fatal("missing secret ID accepted")
		}
	})
}

func TestSecretRPCValueDecoding(t *testing.T) {
	maximum := bytes.Repeat(
		[]byte{0xff},
		encryption.MaxSecretBytes,
	)

	oversized := make(
		[]byte,
		encryption.MaxSecretBytes+1,
	)

	tests := []struct {
		name     string
		encoded  string
		expected []byte
		valid    bool
	}{
		{
			name:     "explicit empty value",
			encoded:  "",
			expected: []byte{},
			valid:    true,
		},
		{
			name:     "plain text",
			encoded:  "YQ==",
			expected: []byte("a"),
			valid:    true,
		},
		{
			name: "binary value",
			encoded: base64.StdEncoding.EncodeToString(
				[]byte{0x00, 0xff, 0x01},
			),
			expected: []byte{0x00, 0xff, 0x01},
			valid:    true,
		},
		{
			name: "multiline value",
			encoded: base64.StdEncoding.EncodeToString(
				[]byte("line one\nline two\n"),
			),
			expected: []byte("line one\nline two\n"),
			valid:    true,
		},
		{
			name: "maximum size",
			encoded: base64.StdEncoding.EncodeToString(
				maximum,
			),
			expected: maximum,
			valid:    true,
		},
		{
			name: "oversized value",
			encoded: base64.StdEncoding.EncodeToString(
				oversized,
			),
		},
		{
			name:    "invalid encoding",
			encoded: "not base64",
		},
		{
			name:    "missing padding",
			encoded: "YQ",
		},
		{
			name:    "noncanonical padding bits",
			encoded: "YR==",
		},
		{
			name:    "encoded newline",
			encoded: "YQ==\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value, err := decodeSecretValue(
				&tt.encoded,
			)
			defer clear(value)

			if tt.valid {
				if err != nil ||
					value == nil ||
					!bytes.Equal(
						value,
						tt.expected,
					) {
					t.Fatal("valid secret value rejected")
				}

				return
			}

			if !errors.Is(
				err,
				centrifuge.ErrorBadRequest,
			) || value != nil {
				t.Fatal("invalid secret value accepted")
			}
		})
	}

	t.Run("missing value", func(t *testing.T) {
		_, err := decodeSecretValue(nil)

		if !errors.Is(err, centrifuge.ErrorBadRequest) {
			t.Fatal("missing secret value accepted")
		}
	})
}

func TestSecretRPCWritePayload(t *testing.T) {
	workspaceID := uuid.New()

	value := base64.StdEncoding.EncodeToString(
		make([]byte, encryption.MaxSecretBytes),
	)

	data, err := json.Marshal(
		map[string]any{
			"workspaceId": workspaceID.String(),
			"name":        "MAXIMUM_SECRET",
			"valueBase64": value,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("preserving normal request size limits")

	_, err = decodeRequest[createSecretRequest](data)

	if !errors.Is(err, centrifuge.ErrorBadRequest) {
		t.Fatal("normal request limit was increased")
	}

	t.Log("accepting maximum secret payload")

	input, err := decodeRequestWithLimit[createSecretRequest](
		data,
		maxSecretRPCRequestBytes,
	)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := decodeSecretValue(
		input.ValueBase64,
	)
	defer clear(decoded)

	if err != nil ||
		len(decoded) != encryption.MaxSecretBytes {
		t.Fatal("maximum secret payload was rejected")
	}

	t.Log("rejecting oversized RPC payloads")

	oversized := bytes.Repeat(
		[]byte(" "),
		maxSecretRPCRequestBytes+1,
	)

	_, err = decodeRequestWithLimit[createSecretRequest](
		oversized,
		maxSecretRPCRequestBytes,
	)

	if !errors.Is(err, centrifuge.ErrorBadRequest) {
		t.Fatal("oversized secret request accepted")
	}

	for _, suffix := range []string{
		"",
		`,"valueBase64":null`,
	} {
		raw := fmt.Sprintf(
			`{"workspaceId":"%s","name":"TEST"%s}`,
			workspaceID,
			suffix,
		)

		input, err := decodeRequestWithLimit[createSecretRequest](
			[]byte(raw),
			maxSecretRPCRequestBytes,
		)
		if err != nil {
			t.Fatal(err)
		}

		_, err = decodeSecretValue(input.ValueBase64)

		if !errors.Is(err, centrifuge.ErrorBadRequest) {
			t.Fatal("missing or null secret value accepted")
		}
	}
}

func TestSecretRPCErrorMapping(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name     string
		input    error
		expected error
	}{
		{
			"access denied",
			workspaces.ErrAccessDenied,
			centrifuge.ErrorPermissionDenied,
		},
		{
			"invalid input",
			secrets.ErrInvalidInput,
			centrifuge.ErrorBadRequest,
		},
		{
			"not found",
			secrets.ErrNotFound,
			errSecretNotFound,
		},
		{
			"conflict",
			secrets.ErrConflict,
			errSecretConflict,
		},
		{
			"encryption unavailable",
			secrets.ErrEncryptionUnavailable,
			errSecretEncryptionUnavailable,
		},
		{
			"internal error",
			errors.New("PRIVATE_DIAGNOSTIC"),
			centrifuge.ErrorInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := mapSecretError(
				ctx,
				fmt.Errorf(
					"PRIVATE_DIAGNOSTIC: %w",
					tt.input,
				),
			)

			if !errors.Is(err, tt.expected) {
				t.Fatal("unexpected secret RPC error")
			}

			if strings.Contains(
				err.Error(),
				"PRIVATE_DIAGNOSTIC",
			) {
				t.Fatal("private diagnostics exposed")
			}
		})
	}
}

func TestSecretRPCChannelIsolation(t *testing.T) {
	workspaceID := uuid.New()

	channel := realtime.SecretChannel(workspaceID)

	if channel != "workspace-secrets:"+workspaceID.String() {
		t.Fatal("unexpected secret channel")
	}

	parsed, err := realtime.ParseSecretChannel(channel)

	if err != nil || parsed != workspaceID {
		t.Fatal("valid secret channel rejected")
	}

	invalidChannels := []string{
		"",
		"workspace-secrets:",
		"workspace-secrets:invalid",
		"workspace-secrets:" + uuid.Nil.String(),
		realtime.WorkspaceChannel(workspaceID),
		channel + ":secret",
		"workspace-secrets:" +
			strings.ToUpper(workspaceID.String()),
	}

	for _, invalid := range invalidChannels {
		_, err := realtime.ParseSecretChannel(invalid)

		if err == nil {
			t.Fatal("invalid secret channel accepted")
		}
	}

	_, err = realtime.ParseWorkspaceChannel(channel)

	if err == nil {
		t.Fatal("secret channel accepted as public workspace channel")
	}
}
