package operations

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/operation"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/user"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspace"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/jobs"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

type trackingEnqueuer struct {
	producer *jobs.Producer
	mu       sync.Mutex
	ids      []uuid.UUID
}

func (p *trackingEnqueuer) EnqueueOperationTx(
	ctx context.Context,
	tx *sql.Tx,
	operationID uuid.UUID,
) (int64, error) {
	p.mu.Lock()
	p.ids = append(p.ids, operationID)
	p.mu.Unlock()

	return p.producer.EnqueueOperationTx(
		ctx,
		tx,
		operationID,
	)
}

func (p *trackingEnqueuer) operationIDs() []uuid.UUID {
	p.mu.Lock()
	defer p.mu.Unlock()

	return append([]uuid.UUID(nil), p.ids...)
}

type operationFixture struct {
	ctx                context.Context
	store              *database.Store
	service            *Service
	producer           *trackingEnqueuer
	workspaceID        uuid.UUID
	foreignWorkspaceID uuid.UUID
	ownerID            uuid.UUID
	adminID            uuid.UUID
	memberID           uuid.UUID
	viewerID           uuid.UUID
	outsiderID         uuid.UUID
}

func newOperationFixture(t *testing.T) operationFixture {
	t.Helper()

	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("operation tests require swellfin_test database")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		90*time.Second,
	)
	t.Cleanup(cancel)

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	producer, err := jobs.NewProducer(ctx, store.SQLDB())
	if err != nil {
		t.Fatal(err)
	}

	tracker := &trackingEnqueuer{
		producer: producer,
	}

	service, err := NewService(store, tracker)
	if err != nil {
		t.Fatal(err)
	}

	f := operationFixture{
		ctx:                ctx,
		store:              store,
		service:            service,
		producer:           tracker,
		workspaceID:        uuid.New(),
		foreignWorkspaceID: uuid.New(),
		ownerID:            uuid.New(),
		adminID:            uuid.New(),
		memberID:           uuid.New(),
		viewerID:           uuid.New(),
		outsiderID:         uuid.New(),
	}

	t.Cleanup(func() {
		cleanupOperationFixture(t, f)
	})

	hash, err := security.HashPassword(
		"integration-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	err = database.WithTx(
		ctx,
		store.Client,
		func(client *ent.Client) error {
			for _, id := range []uuid.UUID{
				f.ownerID,
				f.adminID,
				f.memberID,
				f.viewerID,
				f.outsiderID,
			} {
				_, err := client.User.Create().
					SetID(id).
					SetEmail(id.String() + "@example.com").
					SetDisplayName("Operation Integration Test").
					SetPasswordHash(hash).
					Save(ctx)
				if err != nil {
					return err
				}
			}

			for _, id := range []uuid.UUID{
				f.workspaceID,
				f.foreignWorkspaceID,
			} {
				_, err := client.Workspace.Create().
					SetID(id).
					SetName("Operation Integration Test").
					SetSlug("test-" + id.String()).
					Save(ctx)
				if err != nil {
					return err
				}
			}

			memberships := []struct {
				userID      uuid.UUID
				workspaceID uuid.UUID
				role        workspacemembership.Role
			}{
				{f.ownerID, f.workspaceID, workspacemembership.RoleOwner},
				{f.adminID, f.workspaceID, workspacemembership.RoleAdmin},
				{f.memberID, f.workspaceID, workspacemembership.RoleMember},
				{f.viewerID, f.workspaceID, workspacemembership.RoleViewer},
				{f.outsiderID, f.foreignWorkspaceID, workspacemembership.RoleOwner},
				{f.ownerID, f.foreignWorkspaceID, workspacemembership.RoleAdmin},
			}

			for _, membership := range memberships {
				_, err := client.WorkspaceMembership.
					Create().
					SetUserID(membership.userID).
					SetWorkspaceID(membership.workspaceID).
					SetRole(membership.role).
					Save(ctx)
				if err != nil {
					return err
				}
			}

			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return f
}

func cleanupOperationFixture(
	t *testing.T,
	f operationFixture,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	for _, id := range f.producer.operationIDs() {
		_, err := f.store.SQLDB().ExecContext(
			ctx,
			`DELETE FROM public.river_job
			WHERE kind = $1
			AND args->>'operationId' = $2`,
			OperationArgsKind(),
			id.String(),
		)
		if err != nil {
			t.Errorf("cleanup River job: %v", err)
		}
	}

	client := f.store.Client

	workspaceIDs := []uuid.UUID{
		f.workspaceID,
		f.foreignWorkspaceID,
	}

	userIDs := []uuid.UUID{
		f.ownerID,
		f.adminID,
		f.memberID,
		f.viewerID,
		f.outsiderID,
	}

	operations := []struct {
		name string
		run  func(context.Context) (int, error)
	}{
		{
			name: "operations",
			run: client.Operation.Delete().
				Where(operation.WorkspaceIDIn(workspaceIDs...)).
				Exec,
		},
		{
			name: "memberships",
			run: client.WorkspaceMembership.Delete().
				Where(
					workspacemembership.WorkspaceIDIn(workspaceIDs...),
				).
				Exec,
		},
		{
			name: "workspaces",
			run: client.Workspace.Delete().
				Where(workspace.IDIn(workspaceIDs...)).
				Exec,
		},
		{
			name: "users",
			run: client.User.Delete().
				Where(user.IDIn(userIDs...)).
				Exec,
		},
	}

	for _, operation := range operations {
		if _, err := operation.run(ctx); err != nil {
			t.Errorf(
				"cleanup %s failed: %v",
				operation.name,
				err,
			)
		}
	}
}

func OperationArgsKind() string {
	return (jobs.OperationArgs{}).Kind()
}

func (f operationFixture) jobCount(
	t *testing.T,
	operationID uuid.UUID,
) int {
	t.Helper()

	var count int

	err := f.store.SQLDB().QueryRowContext(
		f.ctx,
		`SELECT COUNT(*)
		FROM public.river_job
		WHERE kind = $1
		AND args->>'operationId' = $2`,
		OperationArgsKind(),
		operationID.String(),
	).Scan(&count)
	if err != nil {
		t.Fatal(err)
	}

	return count
}
