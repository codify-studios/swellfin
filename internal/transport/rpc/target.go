package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
)

var (
	errTargetNotFound = &centrifuge.Error{
		Code:    404,
		Message: "deployment target not found",
	}

	errTargetConflict = &centrifuge.Error{
		Code:    409,
		Message: "deployment target conflict",
	}
)

type listTargetProvidersRequest struct {
	WorkspaceID uuid.UUID `json:"workspaceId"`
}

type listTargetsRequest struct {
	WorkspaceID uuid.UUID       `json:"workspaceId"`
	Archived    json.RawMessage `json:"archived,omitempty"`
}

type getTargetRequest struct {
	WorkspaceID uuid.UUID `json:"workspaceId"`
	TargetID    uuid.UUID `json:"targetId"`
}

type createTargetRequest struct {
	WorkspaceID uuid.UUID `json:"workspaceId"`
	targets.CreateInput
}

type updateTargetRequest struct {
	WorkspaceID uuid.UUID `json:"workspaceId"`
	TargetID    uuid.UUID `json:"targetId"`
	Name        *string   `json:"name"`
	Slug        *string   `json:"slug"`
	Description *string   `json:"description"`
}

type targetLifecycleRequest struct {
	WorkspaceID uuid.UUID `json:"workspaceId"`
	TargetID    uuid.UUID `json:"targetId"`
}

func (r *Router) listTargetProviders(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{}, centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[listTargetProvidersRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil {
		return centrifuge.RPCReply{}, centrifuge.ErrorBadRequest
	}

	result, err := r.targetService.ListProviders(
		ctx,
		actorID,
		input.WorkspaceID,
	)
	if err != nil {
		return centrifuge.RPCReply{}, mapTargetError(ctx, err)
	}

	return encodeResourceReply(
		ctx,
		targets.ProvidersResponse{
			Providers: result,
		},
	)
}

func (r *Router) listTargets(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[listTargetsRequest](
		data,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	list := r.targetService.List

	switch string(input.Archived) {
	case "", "false":

	case "true":
		list = r.targetService.ListArchived

	default:
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := list(
		ctx,
		actorID,
		input.WorkspaceID,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapTargetError(ctx, err)
	}

	return encodeResourceReply(
		ctx,
		targets.ListResponse{
			Targets: result,
		},
	)
}

func (r *Router) getTarget(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[getTargetRequest](
		data,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.TargetID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.targetService.Get(
		ctx,
		actorID,
		input.WorkspaceID,
		input.TargetID,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapTargetError(ctx, err)
	}

	return encodeResourceReply(ctx, result)
}

func (r *Router) createTarget(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[createTargetRequest](
		data,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.targetService.Create(
		ctx,
		actorID,
		input.WorkspaceID,
		input.CreateInput,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapTargetError(ctx, err)
	}

	r.publishWorkspaceEvent(
		ctx,
		input.WorkspaceID,
		realtime.EventTargetCreated,
	)

	return encodeResourceReply(ctx, result)
}

func (r *Router) updateTarget(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[updateTargetRequest](
		data,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.TargetID == uuid.Nil ||
		input.Name == nil ||
		input.Slug == nil ||
		input.Description == nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.targetService.Update(
		ctx,
		actorID,
		input.WorkspaceID,
		input.TargetID,
		targets.UpdateInput{
			Name:        *input.Name,
			Slug:        *input.Slug,
			Description: *input.Description,
		},
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapTargetError(ctx, err)
	}

	if result.Changed {
		r.publishWorkspaceEvent(
			ctx,
			input.WorkspaceID,
			realtime.EventTargetUpdated,
		)
	}

	return encodeResourceReply(
		ctx,
		result.Target,
	)
}

func (r *Router) setTargetArchived(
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

	input, err := decodeRequest[targetLifecycleRequest](
		data,
	)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.TargetID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	operation := r.targetService.Restore
	eventType := realtime.EventTargetRestored

	if archived {
		operation = r.targetService.Archive
		eventType = realtime.EventTargetArchived
	}

	result, err := operation(
		ctx,
		actorID,
		input.WorkspaceID,
		input.TargetID,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapTargetError(ctx, err)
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
		result.Target,
	)
}

func mapTargetError(
	ctx context.Context,
	err error,
) error {
	switch {
	case errors.Is(err, workspaces.ErrAccessDenied):
		return centrifuge.ErrorPermissionDenied

	case errors.Is(err, targets.ErrInvalidInput):
		return centrifuge.ErrorBadRequest

	case errors.Is(err, targets.ErrNotFound):
		return errTargetNotFound

	case errors.Is(err, targets.ErrConflict):
		return errTargetConflict

	default:
		slog.ErrorContext(
			ctx,
			"deployment target operation failed",
			"error", err,
		)

		return centrifuge.ErrorInternal
	}
}
