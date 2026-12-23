package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/deploymenttarget"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

type targetRPCTestActor struct {
	id  uuid.UUID
	ctx context.Context
}

func TestTargetRPCIntegration(t *testing.T) {
	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("RPC integration tests require swellfin_test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	observer, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := observer.Close(); err != nil {
			t.Errorf("close observer database: %v", err)
		}
	})

	client := store.Client
	passwordHash, err := security.HashPassword("integration-test-password")
	if err != nil {
		t.Fatal(err)
	}

	ownerUser := createRPCUser(t, ctx, client, passwordHash)
	adminUser := createRPCUser(t, ctx, client, passwordHash)
	memberUser := createRPCUser(t, ctx, client, passwordHash)
	viewerUser := createRPCUser(t, ctx, client, passwordHash)
	foreignUser := createRPCUser(t, ctx, client, passwordHash)
	workspace := createRPCWorkspace(t, ctx, client)
	foreignWorkspace := createRPCWorkspace(t, ctx, client)

	registerRPCTargetCleanup(t, client, workspace.ID, foreignWorkspace.ID)

	createRPCMembership(t, ctx, client, ownerUser.ID, workspace.ID, workspacemembership.RoleOwner)
	createRPCMembership(t, ctx, client, adminUser.ID, workspace.ID, workspacemembership.RoleAdmin)
	createRPCMembership(t, ctx, client, memberUser.ID, workspace.ID, workspacemembership.RoleMember)
	createRPCMembership(t, ctx, client, viewerUser.ID, workspace.ID, workspacemembership.RoleViewer)
	createRPCMembership(t, ctx, client, foreignUser.ID, foreignWorkspace.ID, workspacemembership.RoleOwner)
	createRPCMembership(t, ctx, client, ownerUser.ID, foreignWorkspace.ID, workspacemembership.RoleViewer)

	authService, err := auth.NewService(client)
	if err != nil {
		t.Fatal(err)
	}

	workspaceService := workspaces.NewService(client)
	projectService := projects.NewService(client, workspaceService)
	environmentService := environments.NewService(client, workspaceService)
	targetService := targets.NewService(client, workspaceService)
	sessions := scs.New()
	router := NewRouter(authService, sessions, workspaceService, projectService, environmentService, targetService)
	publisher := &projectUpdateTestPublisher{}
	router.publisher = publisher

	owner := targetRPCTestActor{ownerUser.ID, createRPCSession(t, ctx, sessions, ownerUser.ID)}
	admin := targetRPCTestActor{adminUser.ID, createRPCSession(t, ctx, sessions, adminUser.ID)}
	member := targetRPCTestActor{memberUser.ID, createRPCSession(t, ctx, sessions, memberUser.ID)}
	viewer := targetRPCTestActor{viewerUser.ID, createRPCSession(t, ctx, sessions, viewerUser.ID)}
	foreignOwner := targetRPCTestActor{foreignUser.ID, createRPCSession(t, ctx, sessions, foreignUser.ID)}

	primary, err := projectService.Create(ctx, owner.id, workspace.ID, projects.CreateInput{
		Name: "Target RPC test", Slug: "target-rpc",
	})
	if err != nil {
		t.Fatal(err)
	}
	projectID := rpcLifecycleProjectID(t, primary)

	env, err := environmentService.Create(ctx, owner.id, workspace.ID, projectID, environments.CreateInput{
		Name: "Development", Slug: "development",
	})
	if err != nil {
		t.Fatal(err)
	}
	environmentID := uuid.MustParse(env.ID)

	foreign, err := targetService.Create(ctx, foreignOwner.id, foreignWorkspace.ID, targets.CreateInput{
		Name: "Foreign", Slug: "foreign", Provider: targets.ProviderPodman,
	})
	if err != nil {
		t.Fatal(err)
	}
	foreignID := uuid.MustParse(foreign.ID)

	call := func(t *testing.T, actor targetRPCTestActor, method string, data []byte, want error) []byte {
		t.Helper()
		reply, err := router.handleRPC(actor.ctx, actor.id.String(), centrifuge.RPCEvent{
			Method: method, Data: data,
		})
		if !errors.Is(err, want) {
			t.Fatalf("%s: expected %v, got %v", method, want, err)
		}
		if want != nil && len(reply.Data) != 0 {
			t.Fatalf("%s returned data with an error", method)
		}
		return reply.Data
	}

	withoutPublication := func(t *testing.T, actor targetRPCTestActor, method string, data []byte, want error) []byte {
		t.Helper()
		before := publisher.calls
		result := call(t, actor, method, data, want)
		if publisher.calls != before {
			t.Fatalf("%s unexpectedly published an event", method)
		}
		return result
	}

	var logs bytes.Buffer
	logger, err := logging.New(&logs, logging.Options{Level: "debug", Format: "json"})
	if err != nil {
		t.Fatal(err)
	}
	previousLogger := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(previousLogger)

	var failAction audit.Action

	// These tests are synchronous, and the failure hook is enabled only
	// around the intended request. The observer uses a separate pool.
	client.AuditEvent.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
			event, ok := mutation.(*ent.AuditEventMutation)
			if ok && event.Op() == ent.OpCreate && failAction != "" {
				action, exists := event.Action()
				if exists && action == string(failAction) {
					return nil, errors.New("injected audit persistence failure")
				}
			}
			return next.Mutate(ctx, mutation)
		})
	})

	auditCount := func(t *testing.T) int {
		t.Helper()
		count, err := observer.Client.AuditEvent.Query().
			Where(auditevent.WorkspaceIDEQ(workspace.ID)).Count(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return count
	}

	rollback := func(t *testing.T, actor targetRPCTestActor, method string, data []byte, action audit.Action) {
		t.Helper()
		before := auditCount(t)
		failAction = action
		defer func() { failAction = "" }()
		withoutPublication(t, actor, method, data, centrifuge.ErrorInternal)
		if auditCount(t) != before {
			t.Fatal("failed mutation changed audit history")
		}
	}

	// Run the entire lifecycle against the same target. In every publication
	// callback, inspect committed data using the independent observer.
	var targetID uuid.UUID

	targetRequest := func(t *testing.T, fields map[string]any) []byte {
		t.Helper()
		return rpcTargetData(t, workspace.ID, targetID, fields)
	}

	bindingRequest := func(t *testing.T, fields map[string]any) []byte {
		t.Helper()
		return rpcEnvironmentData(t, workspace.ID, projectID, environmentID, fields)
	}

	requireTargetState := func(t *testing.T, slug string, archived bool) targets.Summary {
		t.Helper()
		result := requireRPCTargetReply(t, withoutPublication(t, viewer, "target.get", targetRequest(t, nil), nil), workspace.ID)
		if result.ID != targetID.String() || result.Slug != slug || result.Provider != targets.ProviderDocker ||
			(result.ArchivedAt != nil) != archived {
			t.Fatalf("unexpected target state: %+v", result)
		}
		return result
	}

	requireBinding := func(t *testing.T, want *uuid.UUID) {
		t.Helper()
		record, err := observer.Client.Environment.Get(ctx, environmentID)
		if err != nil {
			t.Fatal(err)
		}
		if want == nil {
			if record.DeploymentTargetID != nil {
				t.Fatal("expected an unbound environment")
			}
		} else if record.DeploymentTargetID == nil || *record.DeploymentTargetID != *want {
			t.Fatal("unexpected persisted target binding")
		}
		result := requireRPCEnvironmentReply(t, withoutPublication(t, viewer, "environment.get", bindingRequest(t, nil), nil), workspace.ID, projectID)
		requireRPCTargetBinding(t, result, want)
	}

	mutateTarget := func(t *testing.T, actor targetRPCTestActor, method string, fields map[string]any, eventType realtime.WorkspaceEventType, slug string, archived bool, brokerFailure bool) targets.Summary {
		t.Helper()
		logs.Reset()
		before := publisher.calls
		beforeAudit := auditCount(t)
		var observedID uuid.UUID
		var requestID uuid.UUID
		publisher.onPublish = func(workspaceID uuid.UUID, actualEvent realtime.WorkspaceEventType) error {
			if workspaceID != workspace.ID || actualEvent != eventType {
				t.Fatalf("unexpected publication: %s %s", workspaceID, actualEvent)
			}
			record, err := observer.Client.DeploymentTarget.Query().
				Where(deploymenttarget.WorkspaceIDEQ(workspace.ID), deploymenttarget.SlugEQ(slug)).Only(ctx)
			if err != nil {
				t.Fatalf("target mutation not visible before publication: %v", err)
			}
			observedID = record.ID
			if (record.ArchivedAt != nil) != archived || record.Provider != deploymenttarget.ProviderDocker {
				t.Fatal("wrong committed target state")
			}
			if targetID != uuid.Nil && targetID != observedID {
				t.Fatal("target identity changed")
			}
			requestID = requireRPCTargetAudit(t, ctx, observer.Client, observedID, workspace.ID, actor.id, audit.Action(eventType))
			if auditCount(t) != beforeAudit+1 {
				t.Fatal("expected one committed audit event")
			}
			if brokerFailure {
				return errors.New("broker unavailable")
			}
			return nil
		}
		defer func() { publisher.onPublish = nil }()
		result := requireRPCTargetReply(t, call(t, actor, method, targetRequest(t, fields), nil), workspace.ID)
		if publisher.calls != before+1 || result.ID != observedID.String() ||
			result.Slug != slug || (result.ArchivedAt != nil) != archived {
			t.Fatal("mutation reply and publication do not match committed target")
		}
		requireRPCTargetLogs(t, logs.Bytes(), requestID, method, eventType, brokerFailure)
		return result
	}

	mutateBinding := func(t *testing.T, actor targetRPCTestActor, method string, fields map[string]any, eventType realtime.WorkspaceEventType, want *uuid.UUID, brokerFailure bool) {
		t.Helper()
		logs.Reset()
		before := publisher.calls
		beforeAudit := auditCount(t)
		var requestID uuid.UUID
		publisher.onPublish = func(workspaceID uuid.UUID, actualEvent realtime.WorkspaceEventType) error {
			if workspaceID != workspace.ID || actualEvent != eventType {
				t.Fatalf("unexpected binding publication: %s %s", workspaceID, actualEvent)
			}
			record, err := observer.Client.Environment.Get(ctx, environmentID)
			if err != nil {
				t.Fatal(err)
			}
			if want == nil {
				if record.DeploymentTargetID != nil {
					t.Fatal("unbinding not committed before publication")
				}
			} else if record.DeploymentTargetID == nil || *record.DeploymentTargetID != *want {
				t.Fatal("binding not committed before publication")
			}
			requestID = requireRPCEnvironmentAudit(t, ctx, observer.Client, environmentID, workspace.ID, actor.id, audit.Action(eventType))
			if auditCount(t) != beforeAudit+1 {
				t.Fatal("expected one committed binding audit event")
			}
			if brokerFailure {
				return errors.New("broker unavailable")
			}
			return nil
		}
		defer func() { publisher.onPublish = nil }()
		result := requireRPCEnvironmentReply(t, call(t, actor, method, bindingRequest(t, fields), nil), workspace.ID, projectID)
		if publisher.calls != before+1 || result.ID != environmentID.String() {
			t.Fatal("unexpected binding publication or identity")
		}
		requireRPCTargetBinding(t, result, want)
		requireRPCTargetLogs(t, logs.Bytes(), requestID, method, eventType, brokerFailure)
	}

	t.Log("authorizing provider catalog and empty lists")

	beforeAudit := auditCount(t)
	for _, actor := range []targetRPCTestActor{owner, admin, member, viewer} {
		var catalog targets.ProvidersResponse
		data := withoutPublication(t, actor, "target.providers", targetRequest(t, nil), nil)
		if err := json.Unmarshal(data, &catalog); err != nil {
			t.Fatal(err)
		}
		if len(catalog.Providers) != 2 || catalog.Providers[0].ID != targets.ProviderDocker ||
			catalog.Providers[1].ID != targets.ProviderPodman {
			t.Fatalf("unexpected provider catalog: %+v", catalog)
		}
		requireRPCTargetList(t, withoutPublication(t, actor, "target.list", targetRequest(t, nil), nil), workspace.ID, false)
	}

	withoutPublication(t, foreignOwner, "target.providers", targetRequest(t, nil), centrifuge.ErrorPermissionDenied)
	withoutPublication(t, foreignOwner, "target.list", targetRequest(t, nil), centrifuge.ErrorPermissionDenied)
	if auditCount(t) != beforeAudit {
		t.Fatal("read requests changed audit history")
	}

	createFields := map[string]any{"name": "Docker", "slug": "docker", "description": "First target", "provider": "docker"}
	createData := targetRequest(t, createFields)

	t.Log("rejecting missing and mismatched sessions for every new RPC")

	for _, method := range []string{
		"target.providers", "target.list", "target.get", "target.create",
		"target.update", "target.archive", "target.restore",
		"environment.bindTarget", "environment.unbindTarget",
	} {
		withoutPublication(t, targetRPCTestActor{owner.id, ctx}, method, []byte(`{}`), centrifuge.ErrorUnauthorized)
		withoutPublication(t, targetRPCTestActor{owner.id, viewer.ctx}, method, []byte(`{}`), centrifuge.ErrorUnauthorized)
	}

	t.Log("validating creation, audit rollback and publication")

	for _, actor := range []targetRPCTestActor{member, viewer, foreignOwner} {
		withoutPublication(t, actor, "target.create", createData, centrifuge.ErrorPermissionDenied)
	}
	withoutPublication(t, owner, "target.create", targetRequest(t, map[string]any{
		"name": "Unsupported", "slug": "unsupported", "provider": "kubernetes",
	}), centrifuge.ErrorBadRequest)

	rollback(t, owner, "target.create", createData, audit.ActionTargetCreated)
	requireRPCTargetList(t, withoutPublication(t, viewer, "target.list", targetRequest(t, nil), nil), workspace.ID, false)

	created := mutateTarget(t, owner, "target.create", createFields, realtime.EventTargetCreated, "docker", false, false)
	targetID = uuid.MustParse(created.ID)

	withoutPublication(t, owner, "target.create", createData, errTargetConflict)
	for _, actor := range []targetRPCTestActor{owner, admin, member, viewer} {
		result := requireRPCTargetReply(t, withoutPublication(t, actor, "target.get", targetRequest(t, nil), nil), workspace.ID)
		if result.ID != created.ID {
			t.Fatal("incorrect target returned")
		}
		requireRPCTargetList(t, withoutPublication(t, actor, "target.list", rpcTargetData(t, workspace.ID, uuid.Nil, nil), nil), workspace.ID, false, "docker")
	}
	withoutPublication(t, foreignOwner, "target.get", targetRequest(t, nil), centrifuge.ErrorPermissionDenied)
	withoutPublication(t, owner, "target.get", rpcTargetData(t, workspace.ID, foreignID, nil), errTargetNotFound)
	withoutPublication(t, owner, "target.get", rpcTargetData(t, workspace.ID, uuid.New(), nil), errTargetNotFound)
	withoutPublication(t, owner, "target.get", rpcTargetData(t, foreignWorkspace.ID, targetID, nil), errTargetNotFound)
	requireRPCTargetReply(t, withoutPublication(t, owner, "target.get", rpcTargetData(t, foreignWorkspace.ID, foreignID, nil), nil), foreignWorkspace.ID)

	t.Log("updating metadata transactionally")

	updateFields := map[string]any{"name": "Production Docker", "slug": "production", "description": "Updated"}
	for _, actor := range []targetRPCTestActor{member, viewer, foreignOwner} {
		withoutPublication(t, actor, "target.update", targetRequest(t, updateFields), centrifuge.ErrorPermissionDenied)
	}
	rollback(t, admin, "target.update", targetRequest(t, updateFields), audit.ActionTargetUpdated)
	requireTargetState(t, "docker", false)
	updated := mutateTarget(t, admin, "target.update", updateFields, realtime.EventTargetUpdated, "production", false, false)
	if updated.Name != "Production Docker" || updated.Description != "Updated" {
		t.Fatal("metadata update not returned")
	}

	beforeAudit = auditCount(t)
	withoutPublication(t, admin, "target.update", targetRequest(t, updateFields), nil)
	if auditCount(t) != beforeAudit {
		t.Fatal("unchanged update created an audit event")
	}

	t.Log("binding environment and protecting workspace boundaries")

	bindFields := map[string]any{"targetId": targetID}
	for _, actor := range []targetRPCTestActor{member, viewer, foreignOwner} {
		withoutPublication(t, actor, "environment.bindTarget", bindingRequest(t, bindFields), centrifuge.ErrorPermissionDenied)
		withoutPublication(t, actor, "environment.unbindTarget", bindingRequest(t, nil), centrifuge.ErrorPermissionDenied)
	}

	withoutPublication(t, owner, "environment.bindTarget", bindingRequest(t, map[string]any{"targetId": foreignID}), errEnvironmentNotFound)
	withoutPublication(t, owner, "environment.bindTarget", bindingRequest(t, map[string]any{"targetId": uuid.New()}), errEnvironmentNotFound)
	withoutPublication(t, owner, "environment.bindTarget", rpcEnvironmentData(t, workspace.ID, uuid.New(), environmentID, bindFields), errEnvironmentNotFound)
	rollback(t, owner, "environment.bindTarget", bindingRequest(t, bindFields), audit.ActionEnvironmentTargetBound)
	requireBinding(t, nil)
	mutateBinding(t, owner, "environment.bindTarget", bindFields, realtime.EventEnvironmentTargetBound, &targetID, false)

	beforeAudit = auditCount(t)
	withoutPublication(t, owner, "environment.bindTarget", bindingRequest(t, bindFields), nil)
	withoutPublication(t, owner, "target.archive", targetRequest(t, nil), errTargetConflict)
	if auditCount(t) != beforeAudit {
		t.Fatal("unchanged binding or rejected archival wrote an audit event")
	}
	requireBinding(t, &targetID)

	t.Log("unbinding with rollback and idempotence")

	rollback(t, admin, "environment.unbindTarget", bindingRequest(t, nil), audit.ActionEnvironmentTargetUnbound)
	requireBinding(t, &targetID)
	mutateBinding(t, admin, "environment.unbindTarget", nil, realtime.EventEnvironmentTargetUnbound, nil, false)

	beforeAudit = auditCount(t)
	withoutPublication(t, admin, "environment.unbindTarget", bindingRequest(t, nil), nil)
	if auditCount(t) != beforeAudit {
		t.Fatal("unchanged unbinding created an audit event")
	}

	t.Log("archiving and restoring the unbound target")

	for _, actor := range []targetRPCTestActor{member, viewer, foreignOwner} {
		withoutPublication(t, actor, "target.archive", targetRequest(t, nil), centrifuge.ErrorPermissionDenied)
		withoutPublication(t, actor, "target.restore", targetRequest(t, nil), centrifuge.ErrorPermissionDenied)
	}
	rollback(t, admin, "target.archive", targetRequest(t, nil), audit.ActionTargetArchived)
	requireTargetState(t, "production", false)
	mutateTarget(t, admin, "target.archive", nil, realtime.EventTargetArchived, "production", true, false)
	requireRPCTargetList(t, withoutPublication(t, viewer, "target.list", rpcTargetData(t, workspace.ID, uuid.Nil, nil), nil), workspace.ID, false)
	requireRPCTargetList(t, withoutPublication(t, viewer, "target.list", rpcTargetData(t, workspace.ID, uuid.Nil, map[string]any{"archived": true}), nil), workspace.ID, true, "production")

	beforeAudit = auditCount(t)
	withoutPublication(t, admin, "target.archive", targetRequest(t, nil), nil)
	withoutPublication(t, owner, "target.update", targetRequest(t, updateFields), errTargetConflict)
	withoutPublication(t, owner, "environment.bindTarget", bindingRequest(t, bindFields), errEnvironmentConflict)
	if auditCount(t) != beforeAudit {
		t.Fatal("archived target rejection or no-op wrote an audit event")
	}

	rollback(t, owner, "target.restore", targetRequest(t, nil), audit.ActionTargetRestored)
	requireTargetState(t, "production", true)
	mutateTarget(t, owner, "target.restore", nil, realtime.EventTargetRestored, "production", false, false)

	beforeAudit = auditCount(t)
	withoutPublication(t, owner, "target.restore", targetRequest(t, nil), nil)
	if auditCount(t) != beforeAudit {
		t.Fatal("unchanged restore created an audit event")
	}

	t.Log("committed target and binding changes survive broker failure")

	// Different actor IDs also let us verify each distinct audit record.
	mutateTarget(t, owner, "target.update", map[string]any{
		"name": "Broker Failure", "slug": "committed", "description": "",
	}, realtime.EventTargetUpdated, "committed", false, true)
	requireTargetState(t, "committed", false)
	mutateBinding(t, admin, "environment.bindTarget", bindFields, realtime.EventEnvironmentTargetBound, &targetID, true)
	requireBinding(t, &targetID)

	t.Log("membership revocation and session invalidation")

	_, err = client.WorkspaceMembership.Delete().
		Where(workspacemembership.WorkspaceIDEQ(workspace.ID), workspacemembership.UserIDEQ(viewer.id)).
		Exec(ctx)
	if err != nil {
		t.Fatal(err)
	}
	withoutPublication(t, viewer, "target.get", targetRequest(t, nil), centrifuge.ErrorPermissionDenied)
	withoutPublication(t, viewer, "target.providers", rpcTargetData(t, workspace.ID, uuid.Nil, nil), centrifuge.ErrorPermissionDenied)
	if err := sessions.Store.Delete(sessionToken(admin.ctx)); err != nil {
		t.Fatal(err)
	}
	withoutPublication(t, admin, "target.get", targetRequest(t, nil), centrifuge.ErrorUnauthorized)
	withoutPublication(t, admin, "environment.unbindTarget", bindingRequest(t, nil), centrifuge.ErrorUnauthorized)

	requireRPCTargetAuditCount(t, ctx, observer.Client, targetID, 5)
	requireRPCEnvironmentAuditCount(t, ctx, observer.Client, environmentID, 4)
}

func rpcTargetData(t *testing.T, workspaceID, targetID uuid.UUID, fields map[string]any) []byte {
	t.Helper()
	input := map[string]any{"workspaceId": workspaceID}
	if targetID != uuid.Nil {
		input["targetId"] = targetID
	}
	for key, value := range fields {
		input[key] = value
	}
	return rpcLifecycleJSON(t, input)
}

func requireRPCTargetReply(t *testing.T, data []byte, workspaceID uuid.UUID) targets.Summary {
	t.Helper()
	var result targets.Summary
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	id, err := uuid.Parse(result.ID)
	if err != nil || id == uuid.Nil || result.WorkspaceID != workspaceID.String() ||
		result.Name == "" || result.Slug == "" ||
		(result.Provider != targets.ProviderDocker && result.Provider != targets.ProviderPodman) ||
		result.CreatedAt.IsZero() || result.UpdatedAt.IsZero() {
		t.Fatalf("unexpected target response: %+v", result)
	}
	return result
}

func requireRPCTargetList(t *testing.T, data []byte, workspaceID uuid.UUID, archived bool, expected ...string) {
	t.Helper()
	var result targets.ListResponse
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Targets == nil || len(result.Targets) != len(expected) {
		t.Fatalf("expected %d targets, got %+v", len(expected), result.Targets)
	}
	for i, item := range result.Targets {
		if item.WorkspaceID != workspaceID.String() || item.Slug != expected[i] || (item.ArchivedAt != nil) != archived {
			t.Fatalf("unexpected target list item: %+v", item)
		}
	}
}

func requireRPCTargetBinding(t *testing.T, result environments.Summary, want *uuid.UUID) {
	t.Helper()
	if want == nil {
		if result.DeploymentTargetID != nil {
			t.Fatal("expected an unbound environment response")
		}
	} else if result.DeploymentTargetID == nil || *result.DeploymentTargetID != want.String() {
		t.Fatalf("unexpected environment binding response: %+v", result)
	}
}

func requireRPCTargetAudit(t *testing.T, ctx context.Context, client *ent.Client, targetID, workspaceID, actorID uuid.UUID, action audit.Action) uuid.UUID {
	t.Helper()
	record, err := client.AuditEvent.Query().
		Where(
			auditevent.ResourceIDEQ(targetID),
			auditevent.ResourceTypeEQ(string(audit.ResourceTarget)),
			auditevent.WorkspaceIDEQ(workspaceID),
			auditevent.ActorIDEQ(actorID),
			auditevent.ActorTypeEQ(auditevent.ActorTypeUser),
			auditevent.ActionEQ(string(action)),
			auditevent.OutcomeEQ(auditevent.OutcomeSuccess),
		).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if record.RequestID == nil || *record.RequestID == uuid.Nil {
		t.Fatal("target audit event has no request ID")
	}
	return *record.RequestID
}

func requireRPCTargetLogs(t *testing.T, data []byte, requestID uuid.UUID, method string, eventType realtime.WorkspaceEventType, brokerFailure bool) {
	t.Helper()
	type entry struct {
		Message   string `json:"msg"`
		Method    string `json:"method"`
		Status    string `json:"status"`
		Action    string `json:"action"`
		EventType string `json:"event_type"`
		RequestID string `json:"request_id"`
	}
	var mutation, publication, completion bool
	for _, line := range bytes.Split(data, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var item entry
		if err := json.Unmarshal(line, &item); err != nil {
			t.Fatal(err)
		}
		if item.RequestID != requestID.String() {
			continue
		}
		switch item.Message {
		case "deployment target mutation committed", "environment mutation committed":
			if item.Action != string(eventType) {
				t.Fatal("unexpected mutation log")
			}
			mutation = true
		case "workspace event published":
			if brokerFailure || item.EventType != string(eventType) {
				t.Fatal("unexpected successful publication log")
			}
			publication = true
		case "workspace event publication failed":
			if !brokerFailure || item.EventType != string(eventType) {
				t.Fatal("unexpected failed publication log")
			}
			publication = true
		case "rpc completed":
			if item.Method != method || item.Status != "success" {
				t.Fatal("unexpected RPC completion log")
			}
			completion = true
		}
	}
	if !mutation || !publication || !completion {
		t.Fatalf("missing logs correlated with audit request %s", requestID)
	}
}

func registerRPCTargetCleanup(t *testing.T, client *ent.Client, workspaceIDs ...uuid.UUID) {
	t.Helper()
	// Cleanup is LIFO. Environments must be removed before targets,
	// and targets must be removed before existing workspace cleanup.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := client.DeploymentTarget.Delete().
			Where(deploymenttarget.WorkspaceIDIn(workspaceIDs...)).Exec(ctx); err != nil {
			t.Errorf("cleanup RPC deployment targets: %v", err)
		}
	})
	registerRPCEnvironmentCleanup(t, client, workspaceIDs...)
}

func requireRPCTargetAuditCount(t *testing.T, ctx context.Context, client *ent.Client, targetID uuid.UUID, expected int) {
	t.Helper()
	count, err := client.AuditEvent.Query().
		Where(
			auditevent.ResourceIDEQ(targetID),
			auditevent.ResourceTypeEQ(string(audit.ResourceTarget)),
		).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != expected {
		t.Fatalf("expected %d target audit events, got %d", expected, count)
	}
}
