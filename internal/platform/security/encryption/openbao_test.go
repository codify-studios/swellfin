package encryption

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestOpenBaoEnvelopeAndRewrap(t *testing.T) {
	var version atomic.Uint32
	version.Store(1)

	var redirect atomic.Bool
	var deny atomic.Bool
	var requests atomic.Int64
	var wrongType atomic.Bool

	handler := http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)

			if r.Header.Get("X-Vault-Token") != "test-token" {
				w.WriteHeader(http.StatusForbidden)
				return
			}

			if r.URL.Path == "/v1/transit/keys/swellfin" {
				keyType := "aes256-gcm96"

				if wrongType.Load() {
					keyType = "rsa-2048"
				}

				_ = json.NewEncoder(w).Encode(
					map[string]any{
						"data": map[string]any{
							"type":                   keyType,
							"derived":                true,
							"convergent_encryption":  false,
							"exportable":             false,
							"allow_plaintext_backup": false,
							"latest_version":         version.Load(),
						},
					},
				)

				return
			}

			if redirect.Load() {
				http.Redirect(
					w,
					r,
					"/should-not-be-followed",
					http.StatusTemporaryRedirect,
				)

				return
			}

			if deny.Load() {
				http.Error(
					w,
					"test-sensitive-response-must-not-leak",
					http.StatusForbidden,
				)

				return
			}

			var input struct {
				Plaintext  string `json:"plaintext"`
				Ciphertext string `json:"ciphertext"`
				Context    string `json:"context"`
			}

			err := json.NewDecoder(r.Body).Decode(
				&input,
			)

			if err != nil || input.Context == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}

			seal := func(
				value []byte,
				v uint32,
			) string {
				key := sha256.Sum256(
					fmt.Appendf(nil,
						"test-only:%d:%s",
						v,
						input.Context,
					),
				)

				aead, err := newAEAD(key[:])
				if err != nil {
					panic(err)
				}

				ciphertext := aead.Seal(
					nil,
					nil,
					value,
					nil,
				)

				return fmt.Sprintf(
					"vault:v%d:%s",
					v,
					base64.StdEncoding.EncodeToString(
						ciphertext,
					),
				)
			}

			open := func() ([]byte, error) {
				var v uint32
				var encoded string

				_, err := fmt.Sscanf(
					input.Ciphertext,
					"vault:v%d:%s",
					&v,
					&encoded,
				)
				if err != nil {
					return nil, err
				}

				payload, err := base64.StdEncoding.
					DecodeString(encoded)
				if err != nil {
					return nil, err
				}

				key := sha256.Sum256(
					fmt.Appendf(nil,
						"test-only:%d:%s",
						v,
						input.Context,
					),
				)

				aead, err := newAEAD(key[:])
				if err != nil {
					return nil, err
				}

				return aead.Open(
					nil,
					nil,
					payload,
					nil,
				)
			}

			var result map[string]string

			switch r.URL.Path {
			case "/v1/transit/encrypt/swellfin":
				value, err := base64.StdEncoding.
					DecodeString(input.Plaintext)

				if err != nil ||
					len(value) != KeyBytes {
					w.WriteHeader(http.StatusBadRequest)
					return
				}

				result = map[string]string{
					"ciphertext": seal(
						value,
						version.Load(),
					),
				}

			case "/v1/transit/decrypt/swellfin":
				value, err := open()
				if err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}

				result = map[string]string{
					"plaintext": base64.StdEncoding.
						EncodeToString(value),
				}

			case "/v1/transit/rewrap/swellfin":
				value, err := open()
				if err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}

				result = map[string]string{
					"ciphertext": seal(
						value,
						version.Load(),
					),
				}

			default:
				w.WriteHeader(http.StatusNotFound)
				return
			}

			_ = json.NewEncoder(w).Encode(
				map[string]any{
					"data": result,
				},
			)
		},
	)

	server := httptest.NewTLSServer(handler)
	defer server.Close()

	dir := t.TempDir()

	token := filepath.Join(dir, "token")

	if err := os.WriteFile(
		token,
		[]byte("test-token\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	ca := filepath.Join(dir, "ca.pem")

	certificate := pem.EncodeToMemory(
		&pem.Block{
			Type:  "CERTIFICATE",
			Bytes: server.Certificate().Raw,
		},
	)

	if err := os.WriteFile(
		ca,
		certificate,
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	cfg := OpenBaoConfig{
		Address:    server.URL,
		InstanceID: "test",
		Mount:      "transit",
		KeyName:    "swellfin",
		TokenFile:  token,
		CAFile:     ca,
	}

	ctx := context.Background()

	t.Log("initializing TLS-protected Transit provider")

	provider, err := NewOpenBaoProvider(
		ctx,
		cfg,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()

	service := testService(t, provider)
	binding := testBinding()

	value := []byte("test secret")

	t.Log("encrypting and decrypting secret envelope")

	first, err := service.Seal(
		ctx,
		binding,
		value,
	)
	if err != nil {
		t.Fatal(err)
	}

	got, err := service.Open(
		ctx,
		binding,
		first,
	)

	if err != nil ||
		!bytes.Equal(got, value) {
		t.Fatal("round trip failed", err)
	}

	clear(got)

	t.Log("rejecting foreign workspace context")

	other := binding
	other.WorkspaceID = testBinding().WorkspaceID

	got, err = service.Open(
		ctx,
		other,
		first,
	)

	if err == nil || got != nil {
		t.Fatal("foreign context accepted")
	}

	t.Log("rewrapping data key after Transit rotation")

	version.Store(2)

	rewrapped, err := service.Rewrap(
		ctx,
		binding,
		first,
	)
	if err != nil {
		t.Fatal(err)
	}

	if rewrapped.WrappedKey.Version != 2 ||
		!bytes.Equal(
			rewrapped.Ciphertext,
			first.Ciphertext,
		) {
		t.Fatal("Transit rewrap did not preserve ciphertext")
	}

	got, err = service.Open(
		ctx,
		binding,
		rewrapped,
	)

	if err != nil ||
		!bytes.Equal(got, value) {
		t.Fatal("rewrapped secret cannot be opened", err)
	}

	clear(got)

	t.Log("migrating from OpenBao to local provider")

	local := testLocal(
		t,
		"test-local",
		1,
		testKeyEntry(t, 1),
	)

	migrator := testService(
		t,
		local,
		provider,
	)

	migrated, err := migrator.Rewrap(
		ctx,
		binding,
		rewrapped,
	)
	if err != nil {
		t.Fatal(err)
	}

	got, err = testService(t, local).Open(
		ctx,
		binding,
		migrated,
	)

	if err != nil ||
		!bytes.Equal(got, value) {
		t.Fatal("migration failed", err)
	}

	clear(got)

	t.Log("migrating from local provider to OpenBao")

	toBao, err := testService(
		t,
		provider,
		local,
	).Rewrap(
		ctx,
		binding,
		migrated,
	)
	if err != nil {
		t.Fatal(err)
	}

	got, err = service.Open(
		ctx,
		binding,
		toBao,
	)

	if err != nil ||
		!bytes.Equal(got, value) {
		t.Fatal("migration to Transit failed", err)
	}

	clear(got)

	t.Log("rejecting mismatched wrapping key version")

	badVersion := first
	badVersion.WrappedKey.Version++

	before := requests.Load()

	_, err = service.Open(
		ctx,
		binding,
		badVersion,
	)

	if !errors.Is(err, ErrInvalidEnvelope) ||
		requests.Load() != before {
		t.Fatal("invalid wrapping version forwarded")
	}

	t.Log("rejecting HTTP redirects")

	redirect.Store(true)
	before = requests.Load()

	_, err = service.Seal(
		ctx,
		binding,
		value,
	)

	if !errors.Is(err, ErrProviderUnavailable) ||
		requests.Load() != before+1 {
		t.Fatal("redirect was accepted or not rejected")
	}

	redirect.Store(false)

	t.Log("sanitizing provider failure responses")

	deny.Store(true)

	_, err = service.Seal(
		ctx,
		binding,
		value,
	)

	if !errors.Is(err, ErrProviderUnavailable) ||
		strings.Contains(
			err.Error(),
			"test-sensitive-response",
		) {
		t.Fatal("provider failure not sanitized")
	}

	deny.Store(false)

	t.Log("rejecting insecure HTTP endpoint")

	invalid := cfg

	invalid.Address = strings.Replace(
		cfg.Address,
		"https:",
		"http:",
		1,
	)

	_, err = NewOpenBaoProvider(
		ctx,
		invalid,
	)

	if !errors.Is(err, ErrInvalidConfiguration) {
		t.Fatal("insecure transport accepted")
	}

	t.Log("rejecting incompatible Transit key")

	wrongType.Store(true)

	_, err = NewOpenBaoProvider(
		ctx,
		cfg,
	)

	if !errors.Is(err, ErrInvalidConfiguration) {
		t.Fatal("wrong key algorithm accepted")
	}
}

// TestOpenBaoIntegration runs only against an explicitly
// configured, dedicated OpenBao test instance.
func TestOpenBaoIntegration(t *testing.T) {
	address := os.Getenv(
		"SWELLFIN_TEST_OPENBAO_ADDRESS",
	)

	if address == "" {
		t.Skip(
			"dedicated OpenBao TLS test instance not configured",
		)
	}

	cfg := OpenBaoConfig{
		Address:    address,
		InstanceID: "integration",

		Mount: os.Getenv(
			"SWELLFIN_TEST_OPENBAO_MOUNT",
		),

		KeyName: os.Getenv(
			"SWELLFIN_TEST_OPENBAO_KEY",
		),

		Namespace: os.Getenv(
			"SWELLFIN_TEST_OPENBAO_NAMESPACE",
		),

		TokenFile: os.Getenv(
			"SWELLFIN_TEST_OPENBAO_TOKEN_FILE",
		),

		CAFile: os.Getenv(
			"SWELLFIN_TEST_OPENBAO_CA_FILE",
		),
	}

	ctx := context.Background()

	provider, err := NewOpenBaoProvider(
		ctx,
		cfg,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()

	service := testService(t, provider)
	binding := testBinding()

	value := []byte(
		"disposable integration test",
	)

	envelope, err := service.Seal(
		ctx,
		binding,
		value,
	)
	if err != nil {
		t.Fatal(err)
	}

	rewrapped, err := service.Rewrap(
		ctx,
		binding,
		envelope,
	)
	if err != nil {
		t.Fatal(err)
	}

	got, err := service.Open(
		ctx,
		binding,
		rewrapped,
	)

	if err != nil ||
		!bytes.Equal(got, value) {
		t.Fatal("live OpenBao round trip failed", err)
	}

	clear(got)

	other := binding
	other.VersionID = testBinding().VersionID

	got, err = service.Open(
		ctx,
		other,
		rewrapped,
	)

	if err == nil || got != nil {
		t.Fatal("live OpenBao accepted foreign context")
	}
}
