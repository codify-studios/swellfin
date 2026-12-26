package agents

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func testTargetService(f agentFixture) *targets.Service {
	return targets.NewService(
		f.store.Client,
		workspaces.NewService(f.store.Client),
	)
}

func TestAgentTargetLifecycleActiveAgent(t *testing.T) {
	f := newAgentFixture(t)

	service := testTargetService(f)

	enrollment, connection := createAuthenticatedTestAgent(t, f)

	session := helloTestAgent(t, f, connection)

	t.Log("rejecting archival while an agent is enrolled")

	_, err := service.Archive(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
	)
	if !errors.Is(err, targets.ErrConflict) {
		t.Fatalf("unexpected archive error: %v", err)
	}

	record, err := f.store.Client.DeploymentTarget.Get(
		f.ctx,
		f.targetID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if record.ArchivedAt != nil {
		t.Fatal("target was archived despite active agent")
	}

	if session.SessionID == uuid.Nil {
		t.Fatal("missing agent session")
	}

	t.Log("revoking active agent")

	_, err = f.service.RevokeAgent(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		enrollment.Identity.AgentID,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("archiving target after revocation")

	archived, err := service.Archive(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !archived.Changed || archived.Target.ArchivedAt == nil {
		t.Fatal("target was not archived")
	}

	t.Log("restoring target without restoring agent credentials")

	restored, err := service.Restore(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !restored.Changed || restored.Target.ArchivedAt != nil {
		t.Fatal("target was not restored")
	}

	requireAgentAuthenticationRejected(
		t,
		f,
		connection,
		false,
		ErrAgentRevoked,
	)
}

func TestAgentTargetLifecycleEnrollmentToken(t *testing.T) {
	f := newAgentFixture(t)

	service := testTargetService(f)

	token := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		DefaultEnrollmentTokenTTL,
	)

	requestID := uuid.New()

	ctx := logging.WithRequestID(f.ctx, requestID)

	t.Log("archiving target with unconsumed enrollment token")

	archived, err := service.Archive(
		ctx,
		f.adminID,
		f.workspaceID,
		f.targetID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !archived.Changed || archived.Target.ArchivedAt == nil {
		t.Fatal("target was not archived")
	}

	record, err := f.store.Client.AgentEnrollmentToken.Get(
		f.ctx,
		token.Metadata.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if record.RevokedAt == nil ||
		record.ConsumedAt != nil {
		t.Fatal("enrollment token was not revoked")
	}

	if !record.RevokedAt.Equal(*archived.Target.ArchivedAt) {
		t.Fatal("archive and revocation timestamps differ")
	}

	events, err := f.store.Client.AuditEvent.Query().
		Where(
			auditevent.WorkspaceIDEQ(f.workspaceID),
			auditevent.RequestIDEQ(requestID),
			auditevent.ActionIn(
				string(audit.ActionTargetArchived),
				string(audit.ActionAgentEnrollmentTokenRevoked),
			),
		).
		All(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(events) != 2 {
		t.Fatalf("expected two correlated audit events, got %d", len(events))
	}

	_, request := newEnrollmentRequest(t)

	t.Log("rejecting enrollment while target is archived")

	requireRejectedEnrollment(
		t,
		f,
		token.Token.Reveal(),
		request,
		ErrInvalidEnrollmentToken,
	)

	t.Log("restoring target")

	_, err = service.Restore(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("rejecting enrollment with previously revoked token")

	requireRejectedEnrollment(
		t,
		f,
		token.Token.Reveal(),
		request,
		ErrInvalidEnrollmentToken,
	)

	t.Log("allowing enrollment with a fresh token")

	replacement := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		DefaultEnrollmentTokenTTL,
	)

	response, err := f.service.Enroll(
		f.ctx,
		replacement.Token.Reveal(),
		request,
	)
	if err != nil {
		t.Fatal(err)
	}

	if response.Identity.AgentID == uuid.Nil {
		t.Fatal("replacement enrollment failed")
	}
}

func TestAgentTargetLifecycleRestoreLegacyToken(t *testing.T) {
	f := newAgentFixture(t)

	service := testTargetService(f)

	token := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		DefaultEnrollmentTokenTTL,
	)

	t.Log("simulating archived target with a previously unrevoked token")

	err := f.store.Client.DeploymentTarget.
		UpdateOneID(f.targetID).
		SetArchivedAt(time.Now().UTC()).
		Exec(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	_, err = service.Restore(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
	)
	if err != nil {
		t.Fatal(err)
	}

	record, err := f.store.Client.AgentEnrollmentToken.Get(
		f.ctx,
		token.Metadata.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if record.RevokedAt == nil {
		t.Fatal("restore left a legacy enrollment token usable")
	}

	_, request := newEnrollmentRequest(t)

	requireRejectedEnrollment(
		t,
		f,
		token.Token.Reveal(),
		request,
		ErrInvalidEnrollmentToken,
	)
}

func TestAgentTargetLifecycleAuditRollback(t *testing.T) {
	f := newAgentFixture(t)

	service := testTargetService(f)

	token := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		DefaultEnrollmentTokenTTL,
	)

	injectedErr := errors.New("injected target audit failure")
	failAudit := true
	failures := 0

	f.store.Client.AuditEvent.Use(
		func(next ent.Mutator) ent.Mutator {
			return ent.MutateFunc(
				func(
					ctx context.Context,
					mutation ent.Mutation,
				) (ent.Value, error) {
					event, ok := mutation.(*ent.AuditEventMutation)

					if ok && event.Op() == ent.OpCreate {
						action, exists := event.Action()

						if exists &&
							failAudit &&
							action == string(audit.ActionTargetArchived) {
							failures++
							return nil, injectedErr
						}
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)

	t.Log("injecting archive audit failure after token revocation")

	_, err := service.Archive(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
	)
	if err == nil || failures != 1 {
		t.Fatal("expected target audit failure")
	}

	target, err := f.store.Client.DeploymentTarget.Get(
		f.ctx,
		f.targetID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if target.ArchivedAt != nil {
		t.Fatal("target archival was not rolled back")
	}

	record, err := f.store.Client.AgentEnrollmentToken.Get(
		f.ctx,
		token.Metadata.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if record.RevokedAt != nil ||
		record.ConsumedAt != nil {
		t.Fatal("token revocation was not rolled back")
	}

	count, err := f.store.Client.AuditEvent.Query().
		Where(
			auditevent.WorkspaceIDEQ(f.workspaceID),
			auditevent.ActionEQ(
				string(audit.ActionAgentEnrollmentTokenRevoked),
			),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 0 {
		t.Fatal("token audit event was not rolled back")
	}

	t.Log("retrying archival")

	failAudit = false

	result, err := service.Archive(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !result.Changed || result.Target.ArchivedAt == nil {
		t.Fatal("archive retry failed")
	}
}

func TestAgentTargetLifecycleConcurrentEnrollment(t *testing.T) {
	f := newAgentFixture(t)

	service := testTargetService(f)

	token := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		DefaultEnrollmentTokenTTL,
	)

	_, request := newEnrollmentRequest(t)

	var archiveErr error
	var enrollmentErr error

	start := make(chan struct{})

	var wg sync.WaitGroup

	wg.Add(2)

	go func() {
		defer wg.Done()

		<-start

		_, archiveErr = service.Archive(
			f.ctx,
			f.ownerID,
			f.workspaceID,
			f.targetID,
		)
	}()

	go func() {
		defer wg.Done()

		<-start

		_, enrollmentErr = f.service.Enroll(
			f.ctx,
			token.Token.Reveal(),
			request,
		)
	}()

	close(start)
	wg.Wait()

	target, err := f.store.Client.DeploymentTarget.Get(
		f.ctx,
		f.targetID,
	)
	if err != nil {
		t.Fatal(err)
	}

	record, err := f.store.Client.AgentEnrollmentToken.Get(
		f.ctx,
		token.Metadata.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	switch {
	case archiveErr == nil:
		if !errors.Is(enrollmentErr, ErrInvalidEnrollmentToken) {
			t.Fatalf("unexpected enrollment error: %v", enrollmentErr)
		}

		if target.ArchivedAt == nil ||
			record.RevokedAt == nil ||
			record.ConsumedAt != nil {
			t.Fatal("unexpected state after successful archive")
		}

	case enrollmentErr == nil:
		if !errors.Is(archiveErr, targets.ErrConflict) {
			t.Fatalf("unexpected archive error: %v", archiveErr)
		}

		if target.ArchivedAt != nil ||
			record.RevokedAt != nil ||
			record.ConsumedAt == nil {
			t.Fatal("unexpected state after successful enrollment")
		}

	default:
		t.Fatalf(
			"neither operation succeeded: archive=%v enrollment=%v",
			archiveErr,
			enrollmentErr,
		)
	}
}
