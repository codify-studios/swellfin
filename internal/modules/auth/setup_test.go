package auth

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func newSetupTestClient(
	t *testing.T,
) (context.Context, *ent.Client) {
	t.Helper()

	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		45*time.Second,
	)
	t.Cleanup(cancel)

	parsedURL, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal("invalid test database URL")
	}

	if parsedURL.Scheme != "postgres" &&
		parsedURL.Scheme != "postgresql" {
		t.Fatal("expected PostgreSQL test database URL")
	}

	adminDB, err := sql.Open("pgx", databaseURL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := adminDB.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	schemaName := "auth_test_" + strings.ReplaceAll(
		uuid.NewString(),
		"-",
		"",
	)

	// The schema name is generated internally using a UUID.
	if _, err := adminDB.ExecContext(
		ctx,
		"CREATE SCHEMA "+schemaName,
	); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cleanupCancel()

		if _, err := adminDB.ExecContext(
			cleanupCtx,
			"DROP SCHEMA "+schemaName+" CASCADE",
		); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})

	query := parsedURL.Query()
	query.Set("search_path", schemaName)

	parsedURL.RawQuery = query.Encode()

	db, err := sql.Open("pgx", parsedURL.String())
	if err != nil {
		t.Fatal(err)
	}

	driver := entsql.OpenDB(dialect.Postgres, db)

	client := ent.NewClient(
		ent.Driver(driver),
	)

	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close test client: %v", err)
		}
	})

	// Verify isolation before creating or modifying any tables.
	var currentSchema string

	if err := db.QueryRowContext(
		ctx,
		"SELECT current_schema()",
	).Scan(&currentSchema); err != nil {
		t.Fatal(err)
	}

	if currentSchema != schemaName {
		t.Fatal("test database schema isolation failed")
	}

	if err := client.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	return ctx, client
}

func testSetupInput() SetupInput {
	return SetupInput{
		Email:         "owner@example.test",
		DisplayName:   "Test Owner",
		Password:      "integration-test-password",
		WorkspaceName: "Test Workspace",
		WorkspaceSlug: "test-workspace",
	}
}

func requireSetupCounts(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	expected int,
) {
	t.Helper()

	tests := []struct {
		name  string
		count func(context.Context) (int, error)
	}{
		{
			name:  "users",
			count: client.User.Query().Count,
		},
		{
			name:  "workspaces",
			count: client.Workspace.Query().Count,
		},
		{
			name:  "memberships",
			count: client.WorkspaceMembership.Query().Count,
		},
		{
			name:  "audit events",
			count: client.AuditEvent.Query().Count,
		},
	}

	for _, test := range tests {
		count, err := test.count(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if count != expected {
			t.Errorf(
				"expected %d %s, got %d",
				expected,
				test.name,
				count,
			)
		}
	}
}

func TestSetupAudit(t *testing.T) {
	t.Run("initializes workspace and records audit event", func(t *testing.T) {
		ctx, client := newSetupTestClient(t)

		requestID := uuid.New()
		ctx = logging.WithRequestID(ctx, requestID)

		input := testSetupInput()

		if err := Setup(ctx, client, input); err != nil {
			t.Fatal(err)
		}

		requireSetupCounts(t, ctx, client, 1)

		account, err := client.User.Query().Only(ctx)
		if err != nil {
			t.Fatal(err)
		}

		workspace, err := client.Workspace.Query().Only(ctx)
		if err != nil {
			t.Fatal(err)
		}

		membership, err := client.WorkspaceMembership.
			Query().
			Only(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if membership.UserID != account.ID ||
			membership.WorkspaceID != workspace.ID ||
			membership.Role != workspacemembership.RoleOwner {
			t.Fatal("invalid initial workspace membership")
		}

		record, err := client.AuditEvent.Query().Only(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if record.Action != string(audit.ActionSetupCompleted) ||
			record.ActorType != auditevent.ActorTypeSystem ||
			record.ActorID != nil ||
			record.WorkspaceID == nil ||
			*record.WorkspaceID != workspace.ID ||
			record.ResourceType != string(audit.ResourceUser) ||
			record.ResourceID == nil ||
			*record.ResourceID != account.ID ||
			record.Outcome != auditevent.OutcomeSuccess ||
			record.RequestID == nil ||
			*record.RequestID != requestID ||
			record.CreatedAt.IsZero() {
			t.Fatal("unexpected setup audit event")
		}
	})

	t.Run("generates request ID when missing", func(t *testing.T) {
		ctx, client := newSetupTestClient(t)

		if err := Setup(
			ctx,
			client,
			testSetupInput(),
		); err != nil {
			t.Fatal(err)
		}

		record, err := client.AuditEvent.Query().Only(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if record.RequestID == nil ||
			*record.RequestID == uuid.Nil {
			t.Fatal("setup did not generate request ID")
		}
	})

	t.Run("rejects repeated initialization", func(t *testing.T) {
		ctx, client := newSetupTestClient(t)

		input := testSetupInput()

		if err := Setup(ctx, client, input); err != nil {
			t.Fatal(err)
		}

		input.Email = "another-owner@example.test"

		if err := Setup(ctx, client, input); err == nil {
			t.Fatal("repeated initialization was accepted")
		}

		requireSetupCounts(t, ctx, client, 1)
	})

	t.Run("rolls back setup when audit fails", func(t *testing.T) {
		ctx, client := newSetupTestClient(t)

		auditError := errors.New("audit unavailable")

		client.AuditEvent.Use(
			func(_ ent.Mutator) ent.Mutator {
				return ent.MutateFunc(func(
					_ context.Context,
					_ ent.Mutation,
				) (ent.Value, error) {
					return nil, auditError
				})
			},
		)

		err := Setup(
			ctx,
			client,
			testSetupInput(),
		)

		if !errors.Is(err, auditError) {
			t.Fatalf(
				"expected audit failure, got %v",
				err,
			)
		}

		requireSetupCounts(t, ctx, client, 0)
	})

	t.Run("does not audit invalid setup", func(t *testing.T) {
		ctx, client := newSetupTestClient(t)

		input := testSetupInput()
		input.Email = "invalid-email"

		if err := Setup(ctx, client, input); err == nil {
			t.Fatal("invalid setup was accepted")
		}

		requireSetupCounts(t, ctx, client, 0)
	})
}
