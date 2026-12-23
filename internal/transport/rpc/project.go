package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
)

var (
	errProjectNotFound = &centrifuge.Error{
		Code:    404,
		Message: "project not found",
	}

	errProjectConflict = &centrifuge.Error{
		Code:    409,
		Message: "project conflict",
	}
)

type listProjectsRequest struct {
	WorkspaceID uuid.UUID       `json:"workspaceId"`
	Archived    json.RawMessage `json:"archived,omitempty"`
}

type getProjectRequest struct {
	WorkspaceID uuid.UUID `json:"workspaceId"`
	ProjectID   uuid.UUID `json:"projectId"`
}

type createProjectRequest struct {
	WorkspaceID uuid.UUID `json:"workspaceId"`
	projects.CreateInput
}

type updateProjectRequest struct {
	WorkspaceID uuid.UUID `json:"workspaceId"`
	ProjectID   uuid.UUID `json:"projectId"`
	Name        *string   `json:"name"`
	Slug        *string   `json:"slug"`
	Description *string   `json:"description"`
}

type projectLifecycleRequest struct {
	WorkspaceID uuid.UUID `json:"workspaceId"`
	ProjectID   uuid.UUID `json:"projectId"`
}

type deleteProjectRequest struct {
	WorkspaceID      uuid.UUID `json:"workspaceId"`
	ProjectID        uuid.UUID `json:"projectId"`
	ConfirmationSlug *string   `json:"confirmationSlug"`
}

func (r *Router) listProjects(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[listProjectsRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	list := r.projectService.List

	switch string(input.Archived) {
	case "", "false":

	case "true":
		list = r.projectService.ListArchived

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
			mapProjectError(ctx, err)
	}

	return encodeResourceReply(
		ctx,
		projects.ListResponse{
			Projects: result,
		},
	)
}

func (r *Router) getProject(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[getProjectRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.projectService.Get(
		ctx,
		actorID,
		input.WorkspaceID,
		input.ProjectID,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapProjectError(ctx, err)
	}

	return encodeResourceReply(ctx, result)
}

func (r *Router) createProject(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[createProjectRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.projectService.Create(
		ctx,
		actorID,
		input.WorkspaceID,
		input.CreateInput,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapProjectError(ctx, err)
	}

	r.publishWorkspaceEvent(
		ctx,
		input.WorkspaceID,
		realtime.EventProjectCreated,
	)

	return encodeResourceReply(ctx, result)
}

func (r *Router) updateProject(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[updateProjectRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil ||
		input.Name == nil ||
		input.Slug == nil ||
		input.Description == nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.projectService.Update(
		ctx,
		actorID,
		input.WorkspaceID,
		input.ProjectID,
		projects.UpdateInput{
			Name:        *input.Name,
			Slug:        *input.Slug,
			Description: *input.Description,
		},
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapProjectError(ctx, err)
	}

	if result.Changed {
		r.publishWorkspaceEvent(
			ctx,
			input.WorkspaceID,
			realtime.EventProjectUpdated,
		)
	}

	return encodeResourceReply(
		ctx,
		result.Project,
	)
}

func (r *Router) setProjectArchived(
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

	input, err := decodeRequest[projectLifecycleRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	operation := r.projectService.Restore
	eventType := realtime.EventProjectRestored

	if archived {
		operation = r.projectService.Archive
		eventType = realtime.EventProjectArchived
	}

	result, err := operation(
		ctx,
		actorID,
		input.WorkspaceID,
		input.ProjectID,
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapProjectError(ctx, err)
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
		result.Project,
	)
}

func (r *Router) deleteProject(
	ctx context.Context,
	userID string,
	data []byte,
) (centrifuge.RPCReply, error) {
	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	input, err := decodeRequest[deleteProjectRequest](data)
	if err != nil {
		return centrifuge.RPCReply{}, err
	}

	if input.WorkspaceID == uuid.Nil ||
		input.ProjectID == uuid.Nil ||
		input.ConfirmationSlug == nil ||
		*input.ConfirmationSlug == "" {
		return centrifuge.RPCReply{},
			centrifuge.ErrorBadRequest
	}

	result, err := r.projectService.Delete(
		ctx,
		actorID,
		input.WorkspaceID,
		input.ProjectID,
		projects.DeleteInput{
			ConfirmationSlug: *input.ConfirmationSlug,
		},
	)
	if err != nil {
		return centrifuge.RPCReply{},
			mapProjectError(ctx, err)
	}

	r.publishWorkspaceEvent(
		ctx,
		input.WorkspaceID,
		realtime.EventProjectDeleted,
	)

	return encodeResourceReply(ctx, result)
}

func (r *Router) publishWorkspaceEvent(
	ctx context.Context,
	workspaceID uuid.UUID,
	eventType realtime.WorkspaceEventType,
) {
	if r.publisher == nil {
		return
	}

	err := r.publisher.PublishWorkspaceEvent(
		workspaceID,
		eventType,
	)
	if err != nil {
		slog.WarnContext(
			ctx,
			"workspace event publication failed",
			"workspace_id", workspaceID.String(),
			"event_type", eventType,
			"error", err,
		)

		return
	}

	slog.DebugContext(
		ctx,
		"workspace event published",
		"workspace_id", workspaceID.String(),
		"event_type", eventType,
	)
}

func mapProjectError(
	ctx context.Context,
	err error,
) error {
	switch {
	case errors.Is(err, workspaces.ErrAccessDenied):
		return centrifuge.ErrorPermissionDenied

	case errors.Is(err, projects.ErrInvalidInput):
		return centrifuge.ErrorBadRequest

	case errors.Is(err, projects.ErrNotFound):
		return errProjectNotFound

	case errors.Is(err, projects.ErrConflict):
		return errProjectConflict

	default:
		slog.ErrorContext(
			ctx,
			"project operation failed",
			"error", err,
		)

		return centrifuge.ErrorInternal
	}
}

func encodeResourceReply(
	ctx context.Context,
	value any,
) (centrifuge.RPCReply, error) {
	data, err := json.Marshal(value)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"resource response encoding failed",
			"error", err,
		)

		return centrifuge.RPCReply{},
			centrifuge.ErrorInternal
	}

	return centrifuge.RPCReply{
		Data: data,
	}, nil
}
