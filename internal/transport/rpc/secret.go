package rpc

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"strings"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/secrets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

const maxSecretRPCRequestBytes = 96 * 1024

var (
	errSecretNotFound = &centrifuge.Error{
		Code:    404,
		Message: "secret not found",
	}

	errSecretConflict = &centrifuge.Error{
		Code:    409,
		Message: "secret conflict",
	}

	errSecretEncryptionUnavailable = &centrifuge.Error{
		Code:    503,
		Message: "secret encryption unavailable",
	}
)

type secretScopeRequest struct {
	WorkspaceID   uuid.UUID `json:"workspaceId"`
	ProjectID     uuid.UUID `json:"projectId,omitempty"`
	EnvironmentID uuid.UUID `json:"environmentId,omitempty"`
}

func (r secretScopeRequest) scope() (secrets.Scope, error) {
	if r.WorkspaceID == uuid.Nil ||
		(r.EnvironmentID != uuid.Nil &&
			r.ProjectID == uuid.Nil) {
		return secrets.Scope{}, centrifuge.ErrorBadRequest
	}

	return secrets.Scope{
		WorkspaceID:   r.WorkspaceID,
		ProjectID:     r.ProjectID,
		EnvironmentID: r.EnvironmentID,
	}, nil
}

type secretLookupRequest struct {
	secretScopeRequest
	SecretID uuid.UUID `json:"secretId"`
}

func (r secretLookupRequest) validate() (secrets.Scope, error) {
	if r.SecretID == uuid.Nil {
		return secrets.Scope{}, centrifuge.ErrorBadRequest
	}

	return r.scope()
}

type createSecretRequest struct {
	secretScopeRequest
	Name        string  `json:"name"`
	ValueBase64 *string `json:"valueBase64"`
}

type updateSecretValueRequest struct {
	secretLookupRequest
	ValueBase64 *string `json:"valueBase64"`
}

type deleteSecretRequest struct {
	secretLookupRequest
	ConfirmationName string `json:"confirmationName"`
}

func decodeSecretValue(input *string) ([]byte, error) {
	if input == nil {
		return nil, centrifuge.ErrorBadRequest
	}

	encoded := *input

	if len(encoded) > base64.StdEncoding.EncodedLen(
		encryption.MaxSecretBytes,
	) || strings.ContainsAny(encoded, "\r\n") {
		return nil, centrifuge.ErrorBadRequest
	}

	value, err := base64.StdEncoding.
		Strict().
		DecodeString(encoded)

	if err != nil ||
		len(value) > encryption.MaxSecretBytes {
		clear(value)

		return nil, centrifuge.ErrorBadRequest
	}

	if value == nil {
		value = []byte{}
	}

	return value, nil
}

func (r *Router) handleSecretRPC(
	ctx context.Context,
	userID string,
	method string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)

	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	if r.secretService == nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorInternal
	}

	switch method {
	case "secret.list":
		return r.listSecrets(
			ctx,
			actorID,
			data,
		)

	case "secret.get",
		"secret.versions",
		"secret.disable",
		"secret.enable":

		return r.handleSecretLookup(
			ctx,
			actorID,
			method,
			data,
		)

	case "secret.create":
		return r.createSecret(
			ctx,
			actorID,
			data,
		)

	case "secret.updateValue":
		return r.updateSecretValue(
			ctx,
			actorID,
			data,
		)

	case "secret.delete":
		return r.deleteSecret(
			ctx,
			actorID,
			data,
		)

	default:
		return centrifuge.RPCReply{},
			centrifuge.ErrorMethodNotFound
	}
}

func (r *Router) listSecrets(
	ctx context.Context,
	actorID uuid.UUID,
	data []byte,
) (centrifuge.RPCReply, error) {
	input, err := decodeRequest[secretScopeRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	scope, err := input.scope()
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	items, err := r.secretService.List(
		ctx,
		actorID,
		scope,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapSecretError(ctx, err)
	}

	return encodeResourceReply(
		ctx,
		secrets.ListResponse{
			Secrets: items,
		},
	)
}

func (r *Router) handleSecretLookup(
	ctx context.Context,
	actorID uuid.UUID,
	method string,
	data []byte,
) (centrifuge.RPCReply, error) {
	input, err := decodeRequest[secretLookupRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	scope, err := input.validate()
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	switch method {
	case "secret.get":
		result, err := r.secretService.Get(
			ctx,
			actorID,
			scope,
			input.SecretID,
		)
		if err != nil {
			return centrifuge.RPCReply{},
				mapSecretError(ctx, err)
		}

		return encodeResourceReply(ctx, result)

	case "secret.versions":
		items, err := r.secretService.ListVersions(
			ctx,
			actorID,
			scope,
			input.SecretID,
		)
		if err != nil {
			return centrifuge.RPCReply{},
				mapSecretError(ctx, err)
		}

		return encodeResourceReply(
			ctx,
			secrets.VersionsResponse{
				Versions: items,
			},
		)

	case "secret.disable", "secret.enable":
		var result secrets.MutationResult

		if method == "secret.disable" {
			result, err = r.secretService.Disable(
				ctx,
				actorID,
				scope,
				input.SecretID,
			)
		} else {
			result, err = r.secretService.Enable(
				ctx,
				actorID,
				scope,
				input.SecretID,
			)
		}

		if err != nil {
			return centrifuge.RPCReply{},
				mapSecretError(ctx, err)
		}

		if result.Changed {
			r.publishSecretChanged(
				ctx,
				scope.WorkspaceID,
			)
		}

		return encodeResourceReply(
			ctx,
			result.Secret,
		)

	default:
		return centrifuge.RPCReply{},
			centrifuge.ErrorMethodNotFound
	}
}

func (r *Router) createSecret(
	ctx context.Context,
	actorID uuid.UUID,
	data []byte,
) (centrifuge.RPCReply, error) {
	input, err := decodeRequestWithLimit[createSecretRequest](
		data,
		maxSecretRPCRequestBytes,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	scope, err := input.scope()
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	value, err := decodeSecretValue(input.ValueBase64)
	input.ValueBase64 = nil

	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	defer clear(value)

	result, err := r.secretService.Create(
		ctx,
		actorID,
		scope,
		secrets.CreateInput{
			Name:  input.Name,
			Value: value,
		},
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapSecretError(ctx, err)
	}

	r.publishSecretChanged(
		ctx,
		scope.WorkspaceID,
	)

	return encodeResourceReply(ctx, result)
}

func (r *Router) updateSecretValue(
	ctx context.Context,
	actorID uuid.UUID,
	data []byte,
) (centrifuge.RPCReply, error) {
	input, err := decodeRequestWithLimit[updateSecretValueRequest](
		data,
		maxSecretRPCRequestBytes,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	scope, err := input.validate()
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	value, err := decodeSecretValue(input.ValueBase64)
	input.ValueBase64 = nil

	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	defer clear(value)

	result, err := r.secretService.UpdateValue(
		ctx,
		actorID,
		scope,
		input.SecretID,
		secrets.UpdateValueInput{
			Value: value,
		},
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapSecretError(ctx, err)
	}

	if result.Changed {
		r.publishSecretChanged(
			ctx,
			scope.WorkspaceID,
		)
	}

	return encodeResourceReply(
		ctx,
		result.Secret,
	)
}

func (r *Router) deleteSecret(
	ctx context.Context,
	actorID uuid.UUID,
	data []byte,
) (centrifuge.RPCReply, error) {
	input, err := decodeRequest[deleteSecretRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	scope, err := input.validate()
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	result, err := r.secretService.Delete(
		ctx,
		actorID,
		scope,
		input.SecretID,
		secrets.DeleteInput{
			ConfirmationName: input.ConfirmationName,
		},
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapSecretError(ctx, err)
	}

	r.publishSecretChanged(
		ctx,
		scope.WorkspaceID,
	)

	return encodeResourceReply(ctx, result)
}

func (r *Router) publishSecretChanged(
	ctx context.Context,
	workspaceID uuid.UUID,
) {
	if r.secretPublisher == nil {
		return
	}

	if err := r.secretPublisher.PublishSecretChanged(
		workspaceID,
	); err != nil {
		// Never log arbitrary provider or transport errors.
		slog.WarnContext(
			ctx,
			"secret notification publication failed",
			"workspace_id", workspaceID.String(),
		)

		return
	}

	slog.DebugContext(
		ctx,
		"secret notification published",
		"workspace_id", workspaceID.String(),
		"event_type", "secret.changed",
	)
}

func mapSecretError(
	ctx context.Context,
	err error,
) error {
	switch {
	case errors.Is(err, workspaces.ErrAccessDenied):
		return centrifuge.ErrorPermissionDenied

	case errors.Is(err, secrets.ErrInvalidInput):
		return centrifuge.ErrorBadRequest

	case errors.Is(err, secrets.ErrNotFound):
		return errSecretNotFound

	case errors.Is(err, secrets.ErrConflict):
		return errSecretConflict

	case errors.Is(err, secrets.ErrEncryptionUnavailable):
		slog.WarnContext(
			ctx,
			"secret encryption unavailable",
		)

		return errSecretEncryptionUnavailable

	default:
		slog.ErrorContext(
			ctx,
			"secret operation failed",
		)

		return centrifuge.ErrorInternal
	}
}
