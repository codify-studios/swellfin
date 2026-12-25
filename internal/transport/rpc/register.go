package rpc

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/centrifugal/centrifuge"

	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
)

const refreshInterval = 30 * time.Second

func (r *Router) Register(node *centrifuge.Node) {
	publisher := realtime.NewPublisher(node)

	r.publisher = publisher
	r.secretPublisher = publisher

	node.OnConnecting(func(
		ctx context.Context,
		event centrifuge.ConnectEvent,
	) (centrifuge.ConnectReply, error) {
		userID, err := r.validateSession(
			ctx,
			sessionToken(ctx),
		)

		if errors.Is(err, auth.ErrInvalidCredentials) {
			return centrifuge.ConnectReply{},
				centrifuge.DisconnectInvalidToken
		}

		if err != nil {
			slog.ErrorContext(
				ctx,
				"centrifuge authentication failed",
				"error", err,
			)

			return centrifuge.ConnectReply{},
				centrifuge.ErrorInternal
		}

		return centrifuge.ConnectReply{
			Credentials: &centrifuge.Credentials{
				UserID: userID,
				ExpireAt: time.Now().
					Add(refreshInterval).
					Unix(),
			},
			ClientSideRefresh: false,
		}, nil
	})

	node.OnConnect(func(client *centrifuge.Client) {
		slog.DebugContext(
			client.Context(),
			"realtime client connected",
			"user_id", client.UserID(),
		)

		client.OnRefresh(func(
			event centrifuge.RefreshEvent,
			callback centrifuge.RefreshCallback,
		) {
			userID, err := r.validateSession(
				client.Context(),
				sessionToken(client.Context()),
			)

			if err != nil || userID != client.UserID() {
				callback(
					centrifuge.RefreshReply{
						Expired: true,
					},
					nil,
				)
				return
			}

			callback(
				centrifuge.RefreshReply{
					ExpireAt: time.Now().
						Add(refreshInterval).
						Unix(),
				},
				nil,
			)
		})

		client.OnRPC(func(
			event centrifuge.RPCEvent,
			callback centrifuge.RPCCallback,
		) {
			callback(
				r.handleRPC(
					client.Context(),
					client.UserID(),
					event,
				),
			)
		})

		r.registerSubscriptions(client)

		client.OnPublish(func(
			event centrifuge.PublishEvent,
			callback centrifuge.PublishCallback,
		) {
			callback(
				centrifuge.PublishReply{},
				centrifuge.ErrorPermissionDenied,
			)
		})
	})
}
