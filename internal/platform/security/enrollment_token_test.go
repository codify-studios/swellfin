package security

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestGenerateEnrollmentToken(t *testing.T) {
	seen := make(map[string]struct{})

	for range 100 {
		token, digest := GenerateEnrollmentToken()
		value := token.Reveal()

		if !strings.HasPrefix(
			value,
			EnrollmentTokenPrefix,
		) {
			t.Fatal("invalid token prefix")
		}

		encoded := strings.TrimPrefix(
			value,
			EnrollmentTokenPrefix,
		)

		decoded, err := base64.RawURLEncoding.
			Strict().
			DecodeString(encoded)
		if err != nil {
			t.Fatal("invalid token encoding")
		}

		if len(decoded) != EnrollmentTokenBytes {
			t.Fatal("invalid token length")
		}

		clear(decoded)

		expected := sha256.Sum256([]byte(value))

		if digest != expected {
			t.Fatal("unexpected token digest")
		}

		calculated, err := HashEnrollmentToken(value)
		if err != nil {
			t.Fatal(err)
		}

		if calculated != digest {
			t.Fatal("token digest mismatch")
		}

		if _, exists := seen[value]; exists {
			t.Fatal("duplicate enrollment token")
		}

		seen[value] = struct{}{}
	}
}

func TestHashEnrollmentTokenValidation(t *testing.T) {
	encoded := base64.RawURLEncoding.EncodeToString(
		make([]byte, EnrollmentTokenBytes),
	)

	valid := EnrollmentTokenPrefix + encoded

	tests := []struct {
		name  string
		value string
	}{
		{
			name: "empty token",
		},
		{
			name:  "missing prefix",
			value: encoded,
		},
		{
			name:  "unknown token version",
			value: "sfae_v2_" + encoded,
		},
		{
			name:  "missing token value",
			value: EnrollmentTokenPrefix,
		},
		{
			name:  "short token",
			value: valid[:len(valid)-1],
		},
		{
			name:  "oversized token",
			value: valid + "A",
		},
		{
			name:  "unexpected padding",
			value: valid + "=",
		},
		{
			name:  "leading whitespace",
			value: " " + valid,
		},
		{
			name:  "trailing whitespace",
			value: valid + " ",
		},
		{
			name:  "trailing newline",
			value: valid + "\n",
		},
		{
			name: "invalid alphabet",
			value: EnrollmentTokenPrefix +
				"/" + encoded[1:],
		},
		{
			name: "embedded newline",
			value: EnrollmentTokenPrefix +
				"\n" + encoded[1:],
		},
		{
			name: "null byte",
			value: EnrollmentTokenPrefix +
				"\x00" + encoded[1:],
		},
		{
			name: "noncanonical trailing bits",
			value: EnrollmentTokenPrefix +
				encoded[:len(encoded)-1] + "B",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			digest, err := HashEnrollmentToken(tt.value)

			if !errors.Is(
				err,
				ErrInvalidEnrollmentToken,
			) {
				t.Fatal("expected invalid token error")
			}

			if digest != ([sha256.Size]byte{}) {
				t.Fatal("invalid token returned a digest")
			}

			if err.Error() != ErrInvalidEnrollmentToken.Error() {
				t.Fatal("unexpected error details")
			}
		})
	}
}

func TestEnrollmentTokenRedaction(t *testing.T) {
	token, _ := GenerateEnrollmentToken()
	plaintext := token.Reveal()

	for _, format := range []string{
		"%v",
		"%+v",
		"%#v",
		"%s",
		"%q",
	} {
		t.Run(format, func(t *testing.T) {
			output := fmt.Sprintf(format, token)

			if strings.Contains(output, plaintext) {
				t.Fatal("plaintext token was exposed")
			}

			if !strings.Contains(
				output,
				redactedEnrollmentToken,
			) {
				t.Fatal("missing redaction marker")
			}
		})
	}

	t.Run("structured logging", func(t *testing.T) {
		var output bytes.Buffer

		logger := slog.New(
			slog.NewJSONHandler(&output, nil),
		)

		logger.Info(
			"token generated",
			"token", token,
		)

		if strings.Contains(
			output.String(),
			plaintext,
		) {
			t.Fatal("plaintext token leaked through logging")
		}

		if !strings.Contains(
			output.String(),
			redactedEnrollmentToken,
		) {
			t.Fatal("missing logging redaction")
		}
	})

	t.Run("accidental JSON encoding", func(t *testing.T) {
		encoded, err := json.Marshal(token)
		if err != nil {
			t.Fatal("token encoding failed")
		}

		if bytes.Contains(
			encoded,
			[]byte(plaintext),
		) {
			t.Fatal("plaintext token leaked through JSON")
		}
	})
}
