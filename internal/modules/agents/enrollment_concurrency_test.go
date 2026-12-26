package agents

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentcredential"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

func TestAgentEnrollmentConcurrent(t *testing.T) {
	f := newAgentFixture(t)

	token := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		0,
	)

	const requests = 8

	type response struct {
		result protocol.EnrollmentResponse
		err    error
	}

	start := make(chan struct{})
	responses := make(chan response, requests)

	for range requests {
		_, request := newEnrollmentRequest(t)

		go func(request protocol.EnrollmentRequest) {
			<-start

			result, err := f.service.Enroll(
				f.ctx,
				token.Token.Reveal(),
				request,
			)

			responses <- response{
				result: result,
				err:    err,
			}
		}(request)
	}

	t.Log("attempting concurrent enrollment with one token")

	close(start)

	successful := 0
	rejected := 0

	var enrolled protocol.EnrollmentResponse

	for range requests {
		response := <-responses

		switch {
		case response.err == nil:
			successful++
			enrolled = response.result

			if err := response.result.Validate(); err != nil {
				t.Error(err)
			}

		case errors.Is(
			response.err,
			ErrInvalidEnrollmentToken,
		):
			rejected++

			if response.result.Identity.AgentID != uuid.Nil ||
				response.result.Credential.ID != uuid.Nil ||
				len(response.result.Credential.CertificateChain) != 0 {
				t.Error("rejected enrollment returned credentials")
			}

		default:
			t.Errorf(
				"unexpected enrollment error: %v",
				response.err,
			)
		}
	}

	if t.Failed() {
		t.FailNow()
	}

	if successful != 1 || rejected != requests-1 {
		t.Fatalf(
			"expected one success and %d rejections, got %d and %d",
			requests-1,
			successful,
			rejected,
		)
	}

	t.Log("verifying exactly one persisted agent")

	count, err := f.store.Client.Agent.
		Query().
		Where(agent.TargetIDEQ(f.targetID)).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 1 {
		t.Fatalf("expected one agent, got %d", count)
	}

	count, err = f.store.Client.AgentCredential.
		Query().
		Where(
			agentcredential.AgentIDEQ(
				enrolled.Identity.AgentID,
			),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 1 {
		t.Fatalf("expected one credential, got %d", count)
	}

	record, err := f.store.Client.AgentEnrollmentToken.
		Get(f.ctx, token.Metadata.ID)
	if err != nil {
		t.Fatal(err)
	}

	if record.ConsumedAt == nil || record.RevokedAt != nil {
		t.Fatal("unexpected enrollment token state")
	}

	requireTokenAuditCount(
		t,
		f,
		audit.ActionAgentEnrollmentTokenConsumed,
		1,
	)
}

func TestAgentEnrollmentReplacementRace(t *testing.T) {
	f := newAgentFixture(t)

	token := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		0,
	)

	_, request := newEnrollmentRequest(t)

	type enrollmentResult struct {
		response protocol.EnrollmentResponse
		err      error
	}

	type replacementResult struct {
		response CreateEnrollmentTokenResult
		err      error
	}

	start := make(chan struct{})
	enrollments := make(chan enrollmentResult, 1)
	replacements := make(chan replacementResult, 1)

	go func() {
		<-start

		response, err := f.service.Enroll(
			f.ctx,
			token.Token.Reveal(),
			request,
		)

		enrollments <- enrollmentResult{
			response: response,
			err:      err,
		}
	}()

	go func() {
		<-start

		response, err := f.service.CreateEnrollmentToken(
			f.ctx,
			f.adminID,
			f.workspaceID,
			f.targetID,
			0,
		)

		replacements <- replacementResult{
			response: response,
			err:      err,
		}
	}()

	t.Log("racing enrollment against token replacement")

	close(start)

	enrollment := <-enrollments
	replacement := <-replacements

	record, err := f.store.Client.AgentEnrollmentToken.
		Get(f.ctx, token.Metadata.ID)
	if err != nil {
		t.Fatal(err)
	}

	switch {
	case enrollment.err == nil:
		t.Log("enrollment committed before replacement")

		if !errors.Is(
			replacement.err,
			ErrAgentAlreadyEnrolled,
		) {
			t.Fatalf(
				"unexpected replacement error: %v",
				replacement.err,
			)
		}

		if enrollment.response.Identity.AgentID == uuid.Nil {
			t.Fatal("missing enrolled agent")
		}

		if record.ConsumedAt == nil ||
			record.RevokedAt != nil {
			t.Fatal("unexpected consumed token state")
		}

	case replacement.err == nil:
		t.Log("token replacement committed before enrollment")

		if !errors.Is(
			enrollment.err,
			ErrInvalidEnrollmentToken,
		) {
			t.Fatalf(
				"unexpected enrollment error: %v",
				enrollment.err,
			)
		}

		if replacement.response.Metadata.ID == uuid.Nil {
			t.Fatal("missing replacement token")
		}

		if record.RevokedAt == nil ||
			record.ConsumedAt != nil {
			t.Fatal("unexpected revoked token state")
		}

	default:
		t.Fatalf(
			"both operations failed: enrollment=%v replacement=%v",
			enrollment.err,
			replacement.err,
		)
	}
}

func TestAgentEnrollmentAuditRollback(t *testing.T) {
	f := newAgentFixture(t)

	token := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		0,
	)

	_, request := newEnrollmentRequest(t)

	injectedErr := errors.New("injected enrollment audit failure")

	fail := true
	failures := 0

	var failedCredentialID uuid.UUID

	f.store.Client.AuditEvent.Use(
		func(next ent.Mutator) ent.Mutator {
			return ent.MutateFunc(
				func(
					ctx context.Context,
					mutation ent.Mutation,
				) (ent.Value, error) {
					event, ok := mutation.(*ent.AuditEventMutation)

					if ok && event.Op() == ent.OpCreate && fail {
						action, exists := event.Action()

						if exists &&
							action == string(
								audit.ActionAgentCredentialActivated,
							) {
							failures++

							if id, exists := event.ResourceID(); exists {
								failedCredentialID = id
							}

							return nil, injectedErr
						}
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)

	t.Log("failing final audit event during enrollment")

	requireRejectedEnrollment(
		t,
		f,
		token.Token.Reveal(),
		request,
		ErrUnavailable,
	)

	if failures != 1 || failedCredentialID == uuid.Nil {
		t.Fatal("expected credential activation audit failure")
	}

	t.Log("verifying agent creation was rolled back")

	count, err := f.store.Client.Agent.
		Query().
		Where(agent.TargetIDEQ(f.targetID)).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 0 {
		t.Fatal("agent survived failed enrollment transaction")
	}

	t.Log("verifying credential creation was rolled back")

	_, err = f.store.Client.AgentCredential.Get(
		f.ctx,
		failedCredentialID,
	)

	if !ent.IsNotFound(err) {
		t.Fatalf(
			"expected missing credential, got %v",
			err,
		)
	}

	t.Log("verifying token remains unconsumed")

	record, err := f.store.Client.AgentEnrollmentToken.
		Get(f.ctx, token.Metadata.ID)
	if err != nil {
		t.Fatal(err)
	}

	if record.ConsumedAt != nil || record.RevokedAt != nil {
		t.Fatal("failed enrollment changed token state")
	}

	t.Log("verifying enrollment audit events were rolled back")

	count, err = f.store.Client.AuditEvent.
		Query().
		Where(
			auditevent.WorkspaceIDEQ(f.workspaceID),
			auditevent.ActionIn(
				string(audit.ActionAgentEnrollmentTokenConsumed),
				string(audit.ActionAgentEnrolled),
				string(audit.ActionAgentCredentialIssued),
				string(audit.ActionAgentCredentialActivated),
			),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 0 {
		t.Fatal("enrollment audit events survived rollback")
	}

	t.Log("retrying enrollment with original token and CSR")

	fail = false

	response, err := f.service.Enroll(
		f.ctx,
		token.Token.Reveal(),
		request,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := response.Validate(); err != nil {
		t.Fatal(err)
	}

	if response.Credential.ID == failedCredentialID {
		t.Fatal("failed credential identity was reused")
	}

	requireTokenAuditCount(
		t,
		f,
		audit.ActionAgentEnrollmentTokenConsumed,
		1,
	)
}
