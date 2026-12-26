package security

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"strings"
)

const (
	EnrollmentTokenPrefix = "sfae_v1_"
	EnrollmentTokenBytes  = 32

	redactedEnrollmentToken = "[REDACTED]"
)

var ErrInvalidEnrollmentToken = errors.New(
	"invalid enrollment token",
)

// EnrollmentToken contains a bootstrap secret.
//
// Its normal string and logging representations never
// expose the underlying token value.
type EnrollmentToken struct {
	value string
}

func (t EnrollmentToken) String() string {
	return redactedEnrollmentToken
}

func (t EnrollmentToken) GoString() string {
	return redactedEnrollmentToken
}

func (t EnrollmentToken) LogValue() slog.Value {
	return slog.StringValue(redactedEnrollmentToken)
}

// Reveal returns the plaintext token for its authorized,
// one-time delivery to the operator.
func (t EnrollmentToken) Reveal() string {
	return t.value
}

// GenerateEnrollmentToken generates a random bootstrap token
// and its SHA-256 digest.
func GenerateEnrollmentToken() (
	EnrollmentToken,
	[sha256.Size]byte,
) {
	var random [EnrollmentTokenBytes]byte
	defer clear(random[:])

	rand.Read(random[:])

	value := EnrollmentTokenPrefix +
		base64.RawURLEncoding.EncodeToString(random[:])

	digest := sha256.Sum256([]byte(value))

	return EnrollmentToken{
		value: value,
	}, digest
}

// HashEnrollmentToken validates the canonical token format
// and computes its SHA-256 digest.
func HashEnrollmentToken(
	value string,
) ([sha256.Size]byte, error) {
	var empty [sha256.Size]byte

	encoded, ok := strings.CutPrefix(
		value,
		EnrollmentTokenPrefix,
	)
	if !ok {
		return empty, ErrInvalidEnrollmentToken
	}

	if len(encoded) != base64.RawURLEncoding.EncodedLen(
		EnrollmentTokenBytes,
	) {
		return empty, ErrInvalidEnrollmentToken
	}

	var decoded [EnrollmentTokenBytes]byte
	defer clear(decoded[:])

	n, err := base64.RawURLEncoding.Strict().Decode(
		decoded[:],
		[]byte(encoded),
	)
	if err != nil || n != EnrollmentTokenBytes {
		return empty, ErrInvalidEnrollmentToken
	}

	if base64.RawURLEncoding.EncodeToString(
		decoded[:],
	) != encoded {
		return empty, ErrInvalidEnrollmentToken
	}

	return sha256.Sum256([]byte(value)), nil
}
