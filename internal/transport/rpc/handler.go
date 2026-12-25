package rpc

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

const rpcTimeout = 10 * time.Second

func (r *Router) handleRPC(
	parent context.Context,
	connectedUserID string,
	event centrifuge.RPCEvent,
) (reply centrifuge.RPCReply, err error) {
	ctx, cancel := context.WithTimeout(parent, rpcTimeout)
	defer cancel()

	ctx = logging.WithRequestID(ctx, uuid.New())

	startedAt := time.Now()

	method := "unknown"

	switch event.Method {
	case "system.ping",
		"workspace.list",
		"project.list",
		"project.get",
		"project.create",
		"project.update",
		"project.archive",
		"project.restore",
		"project.delete",
		"environment.list",
		"environment.get",
		"environment.create",
		"environment.update",
		"environment.archive",
		"environment.restore",
		"environment.delete",
		"target.providers",
		"target.list",
		"target.get",
		"target.create",
		"target.update",
		"target.archive",
		"target.restore",
		"environment.bindTarget",
		"environment.unbindTarget",
		"secret.list",
		"secret.get",
		"secret.versions",
		"secret.create",
		"secret.updateValue",
		"secret.disable",
		"secret.enable",
		"secret.delete":

		method = event.Method
	}

	defer func() {
		level := slog.LevelDebug
		status := "success"

		switch {
		case errors.Is(err, centrifuge.ErrorUnauthorized):
			level = slog.LevelWarn
			status = "unauthorized"

		case errors.Is(err, centrifuge.ErrorPermissionDenied):
			level = slog.LevelWarn
			status = "permission_denied"

		case errors.Is(err, centrifuge.ErrorBadRequest):
			status = "bad_request"

		case errors.Is(err, centrifuge.ErrorInternal):
			level = slog.LevelError
			status = "internal_error"

		case errors.Is(err, centrifuge.ErrorMethodNotFound):
			status = "method_not_found"

		case errors.Is(err, errProjectNotFound),
			errors.Is(err, errEnvironmentNotFound),
			errors.Is(err, errTargetNotFound),
			errors.Is(err, errSecretNotFound):
			status = "not_found"

		case errors.Is(err, errProjectConflict),
			errors.Is(err, errEnvironmentConflict),
			errors.Is(err, errTargetConflict),
			errors.Is(err, errSecretConflict):
			status = "conflict"

		case errors.Is(err, errSecretEncryptionUnavailable):
			level = slog.LevelWarn
			status = "encryption_unavailable"

		case err != nil:
			level = slog.LevelWarn
			status = "failed"
		}

		slog.Log(
			ctx,
			level,
			"rpc completed",
			"method", method,
			"user_id", connectedUserID,
			"status", status,
			"duration_ms", time.Since(startedAt).Milliseconds(),
		)
	}()

	userID, err := r.validateSession(
		ctx,
		sessionToken(ctx),
	)

	if errors.Is(err, auth.ErrInvalidCredentials) {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	if err != nil {
		return centrifuge.RPCReply{},
			centrifuge.ErrorInternal
	}

	if userID != connectedUserID {
		return centrifuge.RPCReply{},
			centrifuge.ErrorUnauthorized
	}

	switch method {
	case "system.ping":
		return centrifuge.RPCReply{
			Data: []byte(`{"status":"ok"}`),
		}, nil

	case "workspace.list":
		return r.listWorkspaces(ctx, userID)

	case "project.list":
		return r.listProjects(
			ctx,
			userID,
			event.Data,
		)

	case "project.get":
		return r.getProject(
			ctx,
			userID,
			event.Data,
		)

	case "project.create":
		return r.createProject(
			ctx,
			userID,
			event.Data,
		)

	case "project.update":
		return r.updateProject(
			ctx,
			userID,
			event.Data,
		)

	case "project.archive":
		return r.setProjectArchived(
			ctx,
			userID,
			event.Data,
			true,
		)

	case "project.restore":
		return r.setProjectArchived(
			ctx,
			userID,
			event.Data,
			false,
		)

	case "project.delete":
		return r.deleteProject(
			ctx,
			userID,
			event.Data,
		)

	case "environment.list":
		return r.listEnvironments(
			ctx,
			userID,
			event.Data,
		)

	case "environment.get":
		return r.getEnvironment(
			ctx,
			userID,
			event.Data,
		)

	case "environment.create":
		return r.createEnvironment(
			ctx,
			userID,
			event.Data,
		)

	case "environment.update":
		return r.updateEnvironment(
			ctx,
			userID,
			event.Data,
		)

	case "environment.archive":
		return r.setEnvironmentArchived(
			ctx,
			userID,
			event.Data,
			true,
		)

	case "environment.restore":
		return r.setEnvironmentArchived(
			ctx,
			userID,
			event.Data,
			false,
		)

	case "environment.delete":
		return r.deleteEnvironment(
			ctx,
			userID,
			event.Data,
		)

	case "target.providers":
		return r.listTargetProviders(
			ctx,
			userID,
			event.Data,
		)

	case "target.list":
		return r.listTargets(
			ctx,
			userID,
			event.Data,
		)

	case "target.get":
		return r.getTarget(
			ctx,
			userID,
			event.Data,
		)

	case "target.create":
		return r.createTarget(
			ctx,
			userID,
			event.Data,
		)

	case "target.update":
		return r.updateTarget(
			ctx,
			userID,
			event.Data,
		)

	case "target.archive":
		return r.setTargetArchived(
			ctx,
			userID,
			event.Data,
			true,
		)

	case "target.restore":
		return r.setTargetArchived(
			ctx,
			userID,
			event.Data,
			false,
		)

	case "environment.bindTarget":
		return r.bindEnvironmentTarget(
			ctx,
			userID,
			event.Data,
		)

	case "environment.unbindTarget":
		return r.unbindEnvironmentTarget(
			ctx,
			userID,
			event.Data,
		)

	case "secret.list",
		"secret.get",
		"secret.versions",
		"secret.create",
		"secret.updateValue",
		"secret.disable",
		"secret.enable",
		"secret.delete":

		return r.handleSecretRPC(
			ctx,
			userID,
			method,
			event.Data,
		)

	default:
		return centrifuge.RPCReply{},
			centrifuge.ErrorMethodNotFound
	}
}
