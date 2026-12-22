package rpc

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	workspaces "github.com/codify-studios/swellfin/internal/modules/workspaces"
)

func (r *Router) listWorkspaces(
	ctx context.Context,
	userID string,
) (centrifuge.RPCReply, error) {
	id, err := uuid.Parse(userID)
	if err != nil || id == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	result, err := r.workspaceService.ListForUser(queryCtx, id)
	if err != nil {
		slog.Error("workspace list failed", "error", err)

		return centrifuge.RPCReply{},
			centrifuge.ErrorInternal
	}

	data, err := json.Marshal(workspaces.ListResponse{
		Workspaces: result,
	})
	if err != nil {
		slog.Error("workspace serialization failed", "error", err)

		return centrifuge.RPCReply{},
			centrifuge.ErrorInternal
	}

	return centrifuge.RPCReply{
		Data: data,
	}, nil
}
