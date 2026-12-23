package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
)

var (
	errEnvironmentNotFound = &centrifuge.Error{
		Code:    404,
		Message: "environment not found",
	}

	errEnvironmentConflict = &centrifuge.Error{
		Code:    409,
		Message: "environment conflict",
	}
)

type listEnvironmentsRequest struct {
	WorkspaceID uuid.UUID       `json:"workspaceId"`
	ProjectID   uuid.UUID       `json:"projectId"`
	Archived    json.RawMessage `json:"archived,omitempty"`
}

type getEnvironmentRequest struct {
	WorkspaceID   uuid.UUID `json:"workspaceId"`
	ProjectID     uuid.UUID `json:"projectId"`
	EnvironmentID uuid.UUID `json:"environmentId"`
}

type createEnvironmentRequest struct {
	WorkspaceID uuid.UUID `json:"workspaceId"`
	ProjectID   uuid.UUID `json:"projectId"`
	environments.CreateInput
}

type updateEnvironmentRequest struct {
	WorkspaceID   uuid.UUID `json:"workspaceId"`
	ProjectID     uuid.UUID `json:"projectId"`
	EnvironmentID uuid.UUID `json:"environmentId"`
	Name          *string   `json:"name"`
	Slug          *string   `json:"slug"`
	Description   *string   `json:"description"`
}

type environmentLifecycleRequest struct {
	WorkspaceID   uuid.UUID `json:"workspaceId"`
	ProjectID     uuid.UUID `json:"projectId"`
	EnvironmentID uuid.UUID `json:"environmentId"`
}

type deleteEnvironmentRequest struct {
	WorkspaceID      uuid.UUID `json:"workspaceId"`
	ProjectID        uuid.UUID `json:"projectId"`
	EnvironmentID    uuid.UUID `json:"environmentId"`
	ConfirmationSlug *string   `json:"confirmationSlug"`
}

func (r *Router) listEnvironments(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[listEnvironmentsRequest](
		data,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	list := r.environmentService.List

	switch string(input.Archived) {
	case "", "false":

	case "true":
		list = r.environmentService.ListArchived

	default:
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := list(
		ctx,
		actorID,
		input.WorkspaceID,
		input.ProjectID,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapEnvironmentError(ctx, err)
	}

	return encodeResourceReply(
		ctx,
		environments.ListResponse{
			Environments: result,
		},
	)
}

func (r *Router) getEnvironment(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[getEnvironmentRequest](
		data,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil ||
		input.EnvironmentID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.environmentService.Get(
		ctx,
		actorID,
		input.WorkspaceID,
		input.ProjectID,
		input.EnvironmentID,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapEnvironmentError(ctx, err)
	}

	return encodeResourceReply(ctx, result)
}

func (r *Router) createEnvironment(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[createEnvironmentRequest](
		data,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.environmentService.Create(
		ctx,
		actorID,
		input.WorkspaceID,
		input.ProjectID,
		input.CreateInput,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapEnvironmentError(ctx, err)
	}

	r.publishWorkspaceEvent(
		ctx,
		input.WorkspaceID,
		realtime.EventEnvironmentCreated,
	)

	return encodeResourceReply(ctx, result)
}

func (r *Router) updateEnvironment(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[updateEnvironmentRequest](
		data,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil ||
		input.EnvironmentID == uuid.Nil ||
		input.Name == nil ||
		input.Slug == nil ||
		input.Description == nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.environmentService.Update(
		ctx,
		actorID,
		input.WorkspaceID,
		input.ProjectID,
		input.EnvironmentID,
		environments.UpdateInput{
			Name:        *input.Name,
			Slug:        *input.Slug,
			Description: *input.Description,
		},
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapEnvironmentError(ctx, err)
	}

	if result.Changed {
		r.publishWorkspaceEvent(
			ctx,
			input.WorkspaceID,
			realtime.EventEnvironmentUpdated,
		)
	}

	return encodeResourceReply(
		ctx,
		result.Environment,
	)
}

func (r *Router) setEnvironmentArchived(
	ctx context.Context,
	userID string,
	data []byte,
	archived bool,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[environmentLifecycleRequest](
		data,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil ||
		input.EnvironmentID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	operation := r.environmentService.Restore
	eventType := realtime.EventEnvironmentRestored

	if archived {
		operation = r.environmentService.Archive
		eventType = realtime.EventEnvironmentArchived
	}

	result, err := operation(
		ctx,
		actorID,
		input.WorkspaceID,
		input.ProjectID,
		input.EnvironmentID,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapEnvironmentError(ctx, err)
	}

	if result.Changed {
		r.publishWorkspaceEvent(
			ctx,
			input.WorkspaceID,
			eventType,
		)
	}

	return encodeResourceReply(
		ctx,
		result.Environment,
	)
}

func (r *Router) deleteEnvironment(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[deleteEnvironmentRequest](
		data,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil ||
		input.EnvironmentID == uuid.Nil ||
		input.ConfirmationSlug == nil ||
		*input.ConfirmationSlug == "" {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.environmentService.Delete(
		ctx,
		actorID,
		input.WorkspaceID,
		input.ProjectID,
		input.EnvironmentID,
		environments.DeleteInput{
			ConfirmationSlug: *input.ConfirmationSlug,
		},
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapEnvironmentError(ctx, err)
	}

	r.publishWorkspaceEvent(
		ctx,
		input.WorkspaceID,
		realtime.EventEnvironmentDeleted,
	)

	return encodeResourceReply(ctx, result)
}

func mapEnvironmentError(
	ctx context.Context,
	err error,
) error {
	switch {
	case errors.Is(err, workspaces.ErrAccessDenied):
		return centrifuge.ErrorPermissionDenied

	case errors.Is(err, environments.ErrInvalidInput):
		return centrifuge.ErrorBadRequest

	case errors.Is(err, environments.ErrNotFound):
		return errEnvironmentNotFound

	case errors.Is(err, environments.ErrConflict):
		return errEnvironmentConflict

	default:
		slog.ErrorContext(
			ctx,
			"environment operation failed",
			"error", err,
		)

		return centrifuge.ErrorInternal
	}
}
