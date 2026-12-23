package rpc

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
)

func TestTargetRPCRequestValidation(t *testing.T) {
	// No services are attached: invalid requests must be rejected before
	// entering any service method.
	router := &Router{}
	ctx := context.Background()
	actorID := uuid.NewString()
	workspaceID := uuid.NewString()
	targetID := uuid.NewString()
	projectID := uuid.NewString()
	environmentID := uuid.NewString()

	workspace := fmt.Sprintf(`"workspaceId":%q`, workspaceID)
	target := workspace + fmt.Sprintf(`,"targetId":%q`, targetID)
	environment := workspace + fmt.Sprintf(`,"projectId":%q,"environmentId":%q`, projectID, environmentID)

	type operation func(context.Context, string, []byte) (centrifuge.RPCReply, error)

	archive := func(ctx context.Context, userID string, data []byte) (centrifuge.RPCReply, error) {
		return router.setTargetArchived(ctx, userID, data, true)
	}

	restore := func(ctx context.Context, userID string, data []byte) (centrifuge.RPCReply, error) {
		return router.setTargetArchived(ctx, userID, data, false)
	}

	methods := []struct {
		name string
		run  operation
	}{
		{"target.providers", router.listTargetProviders},
		{"target.list", router.listTargets},
		{"target.get", router.getTarget},
		{"target.create", router.createTarget},
		{"target.update", router.updateTarget},
		{"target.archive", archive},
		{"target.restore", restore},
		{"environment.bindTarget", router.bindEnvironmentTarget},
		{"environment.unbindTarget", router.unbindEnvironmentTarget},
	}

	for _, method := range methods {
		t.Run(method.name, func(t *testing.T) {
			for _, actor := range []string{"", "not-a-uuid", uuid.Nil.String()} {
				reply, err := method.run(ctx, actor, []byte(`{}`))
				if !errors.Is(err, centrifuge.ErrorUnauthorized) || len(reply.Data) != 0 {
					t.Fatalf("invalid actor: expected unauthorized and empty reply, got %v, %v", reply, err)
				}
			}

			for _, payload := range []string{
				"",
				"null",
				`{}`,
				`{"workspaceId":"invalid"}`,
				`{"workspaceId":"00000000-0000-0000-0000-000000000000"}`,
				`{"userId":"` + actorID + `",` + workspace + `}`,
				`{"role":"owner",` + workspace + `}`,
				`{` + workspace + `}{}`,
			} {
				reply, err := method.run(ctx, actorID, []byte(payload))
				if !errors.Is(err, centrifuge.ErrorBadRequest) || len(reply.Data) != 0 {
					t.Fatalf("payload %q: expected bad request and empty reply, got %v, %v", payload, reply, err)
				}
			}
		})
	}

	cases := []struct {
		name    string
		run     operation
		payload string
	}{
		{"catalog rejects target ID", router.listTargetProviders, `{` + target + `}`},
		{"list rejects null archived", router.listTargets, `{` + workspace + `,"archived":null}`},
		{"list rejects string archived", router.listTargets, `{` + workspace + `,"archived":"true"}`},
		{"list rejects numeric archived", router.listTargets, `{` + workspace + `,"archived":1}`},
		{"get requires target ID", router.getTarget, `{` + workspace + `}`},
		{"create rejects credentials", router.createTarget, `{` + workspace + `,"name":"Docker","slug":"docker","description":"","provider":"docker","apiKey":"test"}`},
		{"create rejects host endpoint", router.createTarget, `{` + workspace + `,"name":"Docker","slug":"docker","description":"","provider":"docker","endpoint":"example.com"}`},
		{"update requires name", router.updateTarget, `{` + target + `,"slug":"docker","description":""}`},
		{"update requires slug", router.updateTarget, `{` + target + `,"name":"Docker","description":""}`},
		{"update requires description", router.updateTarget, `{` + target + `,"name":"Docker","slug":"docker"}`},
		{"update rejects null description", router.updateTarget, `{` + target + `,"name":"Docker","slug":"docker","description":null}`},
		{"update rejects provider changes", router.updateTarget, `{` + target + `,"name":"Docker","slug":"docker","description":"","provider":"podman"}`},
		{"archive requires target ID", archive, `{` + workspace + `}`},
		{"restore requires target ID", restore, `{` + workspace + `}`},
		{"archive rejects state field", archive, `{` + target + `,"archived":false}`},
		{"bind requires target ID", router.bindEnvironmentTarget, `{` + environment + `}`},
		{"bind rejects null target ID", router.bindEnvironmentTarget, `{` + environment + `,"targetId":null}`},
		{"bind requires project and environment IDs", router.bindEnvironmentTarget, `{` + target + `}`},
		{"unbind requires environment ID", router.unbindEnvironmentTarget, `{` + workspace + fmt.Sprintf(`,"projectId":%q}`, projectID)},
		{"unbind rejects target ID", router.unbindEnvironmentTarget, `{` + environment + fmt.Sprintf(`,"targetId":%q}`, targetID)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reply, err := tc.run(ctx, actorID, []byte(tc.payload))
			if !errors.Is(err, centrifuge.ErrorBadRequest) || len(reply.Data) != 0 {
				t.Fatalf("expected bad request and empty reply, got %v, %v", reply, err)
			}
		})
	}
}

func TestTargetRPCErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"access denied", workspaces.ErrAccessDenied, centrifuge.ErrorPermissionDenied},
		{"invalid input", targets.ErrInvalidInput, centrifuge.ErrorBadRequest},
		{"not found", targets.ErrNotFound, errTargetNotFound},
		{"conflict", targets.ErrConflict, errTargetConflict},
		{"internal", errors.New("internal database failure"), centrifuge.ErrorInternal},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := mapTargetError(context.Background(), fmt.Errorf("wrapped: %w", tc.err))
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
}
