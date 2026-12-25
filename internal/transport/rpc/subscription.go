package rpc

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
)

const subscriptionTimeout = 5 * time.Second

func (r *Router) authorizeWorkspaceSubscription(
	parent context.Context,
	connectedUserID string,
	channel string,
) error {
	ctx, cancel := context.WithTimeout(
		parent,
		subscriptionTimeout,
	)
	defer cancel()

	workspaceID, err := realtime.ParseWorkspaceChannel(channel)

	secretChannel := false

	if err != nil {
		workspaceID, err = realtime.ParseSecretChannel(channel)
		if err != nil {
			return centrifuge.ErrorPermissionDenied
		}

		secretChannel = true
	}

	if secretChannel && r.secretService == nil {
		return centrifuge.ErrorPermissionDenied
	}

	userID, err := r.validateSession(
		ctx,
		sessionToken(ctx),
	)

	if errors.Is(err, auth.ErrInvalidCredentials) {
		return centrifuge.ErrorUnauthorized
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"subscription authentication failed",
			"error", err,
		)

		return centrifuge.ErrorInternal
	}

	if userID != connectedUserID {
		return centrifuge.ErrorUnauthorized
	}

	actorID, err := uuid.Parse(userID)
	if err != nil || actorID == uuid.Nil {
		return centrifuge.ErrorUnauthorized
	}

	roles := []workspacemembership.Role{
		workspacemembership.RoleOwner,
		workspacemembership.RoleAdmin,
	}

	if !secretChannel {
		roles = append(
			roles,
			workspacemembership.RoleMember,
			workspacemembership.RoleViewer,
		)
	}

	err = r.workspaceService.RequireRole(
		ctx,
		actorID,
		workspaceID,
		roles...,
	)

	if errors.Is(err, workspaces.ErrAccessDenied) {
		return centrifuge.ErrorPermissionDenied
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"subscription authorization failed",
		)

		return centrifuge.ErrorInternal
	}

	return nil
}

func (r *Router) registerSubscriptions(
	client *centrifuge.Client,
) {
	client.OnSubscribe(func(
		event centrifuge.SubscribeEvent,
		callback centrifuge.SubscribeCallback,
	) {
		ctx := logging.WithRequestID(
			client.Context(),
			uuid.New(),
		)

		err := r.authorizeWorkspaceSubscription(
			ctx,
			client.UserID(),
			event.Channel,
		)
		if err != nil {
			slog.WarnContext(
				ctx,
				"realtime subscription rejected",
				"user_id", client.UserID(),
				"error", err,
			)

			callback(
				centrifuge.SubscribeReply{},
				err,
			)

			return
		}

		slog.DebugContext(
			ctx,
			"realtime subscription authorized",
			"user_id", client.UserID(),
			"channel", event.Channel,
		)

		callback(
			centrifuge.SubscribeReply{
				Options: centrifuge.SubscribeOptions{
					ExpireAt: time.Now().
						Add(refreshInterval).
						Unix(),
				},
				ClientSideRefresh: false,
			},
			nil,
		)
	})

	client.OnSubRefresh(func(
		event centrifuge.SubRefreshEvent,
		callback centrifuge.SubRefreshCallback,
	) {
		ctx := logging.WithRequestID(
			client.Context(),
			uuid.New(),
		)

		err := r.authorizeWorkspaceSubscription(
			ctx,
			client.UserID(),
			event.Channel,
		)
		if err != nil {
			slog.WarnContext(
				ctx,
				"realtime subscription expired",
				"user_id", client.UserID(),
				"error", err,
			)

			callback(
				centrifuge.SubRefreshReply{
					Expired: true,
				},
				nil,
			)

			return
		}

		callback(
			centrifuge.SubRefreshReply{
				ExpireAt: time.Now().
					Add(refreshInterval).
					Unix(),
			},
			nil,
		)
	})
}
