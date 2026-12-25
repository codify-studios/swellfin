package encryption

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const ProviderOpenBao = "openbao"

const (
	maxTokenBytes       = 16 * 1024
	maxBaoResponseBytes = 128 * 1024
)

type OpenBaoConfig struct {
	Address    string
	InstanceID string
	Mount      string
	KeyName    string
	Namespace  string
	TokenFile  string
	CAFile     string
}

type OpenBaoProvider struct {
	ref       KeyRef
	base      string
	mount     string
	keyName   string
	namespace string
	tokenFile string
	client    *http.Client
}

var _ KeyProvider = (*OpenBaoProvider)(nil)

// NewOpenBaoProvider requires a verified HTTPS endpoint,
// a private token file and an existing non-exportable,
// derived AES-256-GCM Transit key.
//
// The application does not create, export, delete or
// directly rotate the Transit master key.
func NewOpenBaoProvider(
	ctx context.Context,
	cfg OpenBaoConfig,
) (*OpenBaoProvider, error) {
	address, err := url.Parse(cfg.Address)

	if err != nil ||
		address.Scheme != "https" ||
		address.Hostname() == "" ||
		address.User != nil ||
		address.RawQuery != "" ||
		address.ForceQuery ||
		address.Fragment != "" ||
		address.RawPath != "" ||
		(address.Path != "" && address.Path != "/") {
		return nil, ErrInvalidConfiguration
	}

	if !pathSegment.MatchString(cfg.InstanceID) ||
		!validPath(cfg.Mount) ||
		!pathSegment.MatchString(cfg.KeyName) ||
		(cfg.Namespace != "" && !validPath(cfg.Namespace)) {
		return nil, ErrInvalidConfiguration
	}

	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS13,
	}

	if cfg.CAFile != "" {
		roots, err := loadOpenBaoRoots(cfg.CAFile)
		if err != nil {
			return nil, err
		}

		tlsConfig.RootCAs = roots
	}

	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,

		ForceAttemptHTTP2:      true,
		TLSClientConfig:        tlsConfig,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  8 * time.Second,
		IdleConnTimeout:        30 * time.Second,
		MaxIdleConnsPerHost:    4,
		MaxResponseHeaderBytes: 64 * 1024,
	}

	provider := &OpenBaoProvider{
		ref: KeyRef{
			Provider: ProviderOpenBao,
			KeyID: cfg.InstanceID +
				":" + cfg.Namespace +
				":" + cfg.Mount +
				":" + cfg.KeyName,
		},

		base:      strings.TrimSuffix(address.String(), "/"),
		mount:     cfg.Mount,
		keyName:   cfg.KeyName,
		namespace: cfg.Namespace,
		tokenFile: cfg.TokenFile,

		client: &http.Client{
			Transport: transport,
			Timeout:   15 * time.Second,

			CheckRedirect: func(
				_ *http.Request,
				_ []*http.Request,
			) error {
				return http.ErrUseLastResponse
			},
		},
	}

	if !validRef(provider.ref) {
		transport.CloseIdleConnections()

		return nil, ErrInvalidConfiguration
	}

	if err := provider.checkKey(ctx); err != nil {
		transport.CloseIdleConnections()

		return nil, err
	}

	return provider, nil
}

func loadOpenBaoRoots(
	path string,
) (*x509.CertPool, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, ErrInvalidConfiguration
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrInvalidConfiguration
	}

	const maxCABytes = 1024 * 1024

	pem, err := io.ReadAll(
		io.LimitReader(file, maxCABytes+1),
	)

	if err != nil || len(pem) > maxCABytes {
		return nil, ErrInvalidConfiguration
	}

	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		return nil, ErrInvalidConfiguration
	}

	if !roots.AppendCertsFromPEM(pem) {
		return nil, ErrInvalidConfiguration
	}

	return roots, nil
}

func validPath(path string) bool {
	if len(path) == 0 || len(path) > 200 {
		return false
	}

	for _, segment := range strings.Split(path, "/") {
		if !pathSegment.MatchString(segment) {
			return false
		}
	}

	return true
}

func (p *OpenBaoProvider) Ref() KeyRef {
	return p.ref
}

func (p *OpenBaoProvider) Close() {
	p.client.CloseIdleConnections()
}

func (p *OpenBaoProvider) checkKey(
	ctx context.Context,
) error {
	var key struct {
		Type                 string `json:"type"`
		Derived              bool   `json:"derived"`
		ConvergentEncryption bool   `json:"convergent_encryption"`
		Exportable           bool   `json:"exportable"`
		AllowPlaintextBackup bool   `json:"allow_plaintext_backup"`
		LatestVersion        uint32 `json:"latest_version"`
	}

	err := p.call(
		ctx,
		http.MethodGet,
		"keys",
		nil,
		&key,
	)
	if err != nil {
		return err
	}

	if key.Type != "aes256-gcm96" ||
		!key.Derived ||
		key.ConvergentEncryption ||
		key.Exportable ||
		key.AllowPlaintextBackup ||
		key.LatestVersion == 0 {
		return ErrInvalidConfiguration
	}

	return nil
}

// The derived-key context remains stable across Transit key
// versions, allowing server-side rewrap without changing
// the encrypted secret value.
func (p *OpenBaoProvider) bindingContext(
	binding []byte,
) string {
	data := []byte(
		"swellfin/openbao-transit-wrap/v1\x00",
	)

	data = append(data, p.ref.KeyID...)
	data = append(data, 0)
	data = append(data, binding...)

	digest := sha256.Sum256(data)

	return base64.StdEncoding.EncodeToString(
		digest[:],
	)
}

func (p *OpenBaoProvider) Wrap(
	ctx context.Context,
	dek []byte,
	binding []byte,
) (WrappedKey, error) {
	if len(dek) != KeyBytes ||
		len(binding) == 0 {
		return WrappedKey{}, ErrInvalidEnvelope
	}

	request := struct {
		Plaintext string `json:"plaintext"`
		Context   string `json:"context"`
	}{
		Plaintext: base64.StdEncoding.EncodeToString(dek),
		Context:   p.bindingContext(binding),
	}

	var result struct {
		Ciphertext string `json:"ciphertext"`
	}

	err := p.call(
		ctx,
		http.MethodPost,
		"encrypt",
		request,
		&result,
	)
	if err != nil {
		return WrappedKey{}, err
	}

	return p.parseWrapped(result.Ciphertext)
}

func (p *OpenBaoProvider) Unwrap(
	ctx context.Context,
	wrapped WrappedKey,
	binding []byte,
) ([]byte, error) {
	if err := p.validateWrapped(
		wrapped,
		binding,
	); err != nil {
		return nil, err
	}

	request := struct {
		Ciphertext string `json:"ciphertext"`
		Context    string `json:"context"`
	}{
		Ciphertext: string(wrapped.Ciphertext),
		Context:    p.bindingContext(binding),
	}

	var result struct {
		Plaintext string `json:"plaintext"`
	}

	err := p.call(
		ctx,
		http.MethodPost,
		"decrypt",
		request,
		&result,
	)
	if err != nil {
		return nil, err
	}

	dek, err := base64.StdEncoding.
		Strict().
		DecodeString(result.Plaintext)

	if err != nil || len(dek) != KeyBytes {
		clear(dek)

		return nil, ErrDecryption
	}

	return dek, nil
}

func (p *OpenBaoProvider) Rewrap(
	ctx context.Context,
	wrapped WrappedKey,
	binding []byte,
) (WrappedKey, error) {
	if err := p.validateWrapped(
		wrapped,
		binding,
	); err != nil {
		return WrappedKey{}, err
	}

	request := struct {
		Ciphertext string `json:"ciphertext"`
		Context    string `json:"context"`
	}{
		Ciphertext: string(wrapped.Ciphertext),
		Context:    p.bindingContext(binding),
	}

	var result struct {
		Ciphertext string `json:"ciphertext"`
	}

	err := p.call(
		ctx,
		http.MethodPost,
		"rewrap",
		request,
		&result,
	)
	if err != nil {
		return WrappedKey{}, err
	}

	updated, err := p.parseWrapped(
		result.Ciphertext,
	)

	if err != nil ||
		updated.Version < wrapped.Version {
		return WrappedKey{}, ErrInvalidEnvelope
	}

	return updated, nil
}

func (p *OpenBaoProvider) parseWrapped(
	value string,
) (WrappedKey, error) {
	if len(value) > maxWrappedKeyBytes {
		return WrappedKey{}, ErrInvalidEnvelope
	}

	parts := strings.SplitN(value, ":", 3)

	if len(parts) != 3 ||
		parts[0] != "vault" ||
		!strings.HasPrefix(parts[1], "v") {
		return WrappedKey{}, ErrInvalidEnvelope
	}

	version, err := strconv.ParseUint(
		strings.TrimPrefix(parts[1], "v"),
		10,
		32,
	)

	if err != nil ||
		version == 0 ||
		"v"+strconv.FormatUint(version, 10) != parts[1] {
		return WrappedKey{}, ErrInvalidEnvelope
	}

	raw, err := base64.StdEncoding.
		Strict().
		DecodeString(parts[2])

	if err != nil ||
		len(raw) != KeyBytes+gcmOverhead {
		return WrappedKey{}, ErrInvalidEnvelope
	}

	return WrappedKey{
		Ref:        p.ref,
		Version:    uint32(version),
		Ciphertext: []byte(value),
	}, nil
}

func (p *OpenBaoProvider) validateWrapped(
	wrapped WrappedKey,
	binding []byte,
) error {
	if wrapped.Ref != p.ref ||
		len(binding) == 0 ||
		len(wrapped.Ciphertext) > maxWrappedKeyBytes {
		return ErrInvalidEnvelope
	}

	parsed, err := p.parseWrapped(
		string(wrapped.Ciphertext),
	)

	if err != nil ||
		parsed.Version != wrapped.Version {
		return ErrInvalidEnvelope
	}

	return nil
}

// Do not return or log remote response bodies, token contents,
// request bodies, network error URLs or JSON decoding errors.
// They may contain sensitive material.
func (p *OpenBaoProvider) call(
	ctx context.Context,
	method string,
	operation string,
	input any,
	output any,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	tokenData, err := readPrivateFile(
		p.tokenFile,
		maxTokenBytes,
	)
	if err != nil {
		return ErrProviderUnavailable
	}
	defer clear(tokenData)

	token := strings.TrimSpace(
		string(tokenData),
	)

	if token == "" ||
		strings.ContainsAny(token, " \t\r\n") {
		return ErrProviderUnavailable
	}

	var body []byte

	if input != nil {
		body, err = json.Marshal(input)
		if err != nil {
			return ErrProviderUnavailable
		}
		defer clear(body)
	}

	endpoint := p.base +
		"/v1/" +
		p.mount +
		"/" +
		operation +
		"/" +
		p.keyName

	req, err := http.NewRequestWithContext(
		ctx,
		method,
		endpoint,
		bytes.NewReader(body),
	)
	if err != nil {
		return ErrProviderUnavailable
	}

	req.Header.Set("X-Vault-Token", token)
	req.Header.Set("Accept", "application/json")

	if p.namespace != "" {
		req.Header.Set(
			"X-Vault-Namespace",
			p.namespace,
		)
	}

	if input != nil {
		req.Header.Set(
			"Content-Type",
			"application/json",
		)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		return ErrProviderUnavailable
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return ErrProviderUnavailable
	}

	response, err := io.ReadAll(
		io.LimitReader(
			resp.Body,
			maxBaoResponseBytes+1,
		),
	)
	defer clear(response)

	if err != nil ||
		len(response) > maxBaoResponseBytes {
		return ErrProviderUnavailable
	}

	var result struct {
		Data json.RawMessage `json:"data"`
	}

	if err := json.Unmarshal(
		response,
		&result,
	); err != nil {
		return ErrProviderUnavailable
	}
	defer clear(result.Data)

	if len(result.Data) == 0 ||
		string(result.Data) == "null" {
		return ErrProviderUnavailable
	}

	if err := json.Unmarshal(
		result.Data,
		output,
	); err != nil {
		return ErrProviderUnavailable
	}

	return nil
}
