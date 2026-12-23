package rpc

import (
	"context"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/realtime"
)

type bindEnvironmentTargetRequest struct {
	WorkspaceID   uuid.UUID `json:"workspaceId"`
	ProjectID     uuid.UUID `json:"projectId"`
	EnvironmentID uuid.UUID `json:"environmentId"`
	TargetID      uuid.UUID `json:"targetId"`
}

type unbindEnvironmentTargetRequest struct {
	WorkspaceID   uuid.UUID `json:"workspaceId"`
	ProjectID     uuid.UUID `json:"projectId"`
	EnvironmentID uuid.UUID `json:"environmentId"`
}

func (r *Router) bindEnvironmentTarget(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[bindEnvironmentTargetRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil ||
		input.EnvironmentID == uuid.Nil ||
		input.TargetID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.environmentService.BindTarget(
		ctx,
		actorID,
		input.WorkspaceID,
		input.ProjectID,
		input.EnvironmentID,
		input.TargetID,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapEnvironmentError(ctx, err)
	}

	if result.Changed {
		r.publishWorkspaceEvent(
			ctx,
			input.WorkspaceID,
			realtime.EventEnvironmentTargetBound,
		)
	}

	return encodeResourceReply(ctx, result.Environment)
}

func (r *Router) unbindEnvironmentTarget(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[unbindEnvironmentTargetRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil ||
		input.EnvironmentID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.environmentService.UnbindTarget(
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
			realtime.EventEnvironmentTargetUnbound,
		)
	}

	return encodeResourceReply(ctx, result.Environment)
}
