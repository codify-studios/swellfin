package environments

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func TestEnvironmentService(t *testing.T) {
	ctx, client, hash := openEnvironmentTest(t)

	t.Run("returns_empty_environment_lists", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		active, err := f.service.List(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		archived, err := f.service.ListArchived(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if active == nil || len(active) != 0 ||
			archived == nil || len(archived) != 0 {
			t.Fatal("expected empty environment lists")
		}
	})

	t.Run("creates_environments_for_authorized_roles", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		roles := []struct {
			name string
			id   uuid.UUID
		}{
			{"owner", f.ownerID},
			{"admin", f.adminID},
			{"member", f.memberID},
		}

		for _, role := range roles {
			t.Run(role.name, func(t *testing.T) {
				requestID := uuid.New()

				item := createTestEnvironment(
					t,
					logging.WithRequestID(ctx, requestID),
					f,
					role.id,
					f.workspaceID,
					f.projectID,
					role.name,
				)

				if item.WorkspaceID != f.workspaceID.String() ||
					item.ProjectID != f.projectID.String() ||
					item.Slug != role.name ||
					item.Name != role.name ||
					item.CreatedAt.IsZero() ||
					item.UpdatedAt.IsZero() ||
					item.ArchivedAt != nil {
					t.Fatalf(
						"unexpected environment: %+v",
						item,
					)
				}

				requireEnvironmentAuditEvent(
					t,
					ctx,
					client,
					environmentTestID(t, item),
					f.workspaceID,
					role.id,
					requestID,
					audit.ActionEnvironmentCreated,
				)
			})
		}

		for _, reader := range []uuid.UUID{
			f.ownerID,
			f.adminID,
			f.memberID,
			f.viewerID,
		} {
			items, err := f.service.List(
				ctx,
				reader,
				f.workspaceID,
				f.projectID,
			)
			if err != nil {
				t.Fatal(err)
			}

			slugs := make([]string, 0, len(items))

			for _, item := range items {
				slugs = append(slugs, item.Slug)

				details, err := f.service.Get(
					ctx,
					reader,
					f.workspaceID,
					f.projectID,
					environmentTestID(t, item),
				)
				if err != nil {
					t.Fatal(err)
				}

				requireEnvironmentState(t, item, details)
			}

			expected := []string{
				"admin",
				"member",
				"owner",
			}

			if !slices.Equal(slugs, expected) {
				t.Fatalf(
					"expected %v, got %v",
					expected,
					slugs,
				)
			}
		}

		count, err := client.AuditEvent.
			Query().
			Where(
				auditevent.WorkspaceIDEQ(f.workspaceID),
				auditevent.ResourceTypeEQ(
					string(audit.ResourceEnvironment),
				),
			).
			Count(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if count != 3 {
			t.Fatalf(
				"read operations created audit events: got %d",
				count,
			)
		}
	})

	t.Run("denies_unauthorized_creation", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		for _, actorID := range []uuid.UUID{
			f.viewerID,
			f.outsiderID,
		} {
			_, err := f.service.Create(
				ctx,
				actorID,
				f.workspaceID,
				f.projectID,
				CreateInput{
					Name: "Unauthorized",
					Slug: "unauthorized",
				},
			)

			if !errors.Is(err, workspaces.ErrAccessDenied) {
				t.Fatalf(
					"expected access denied, got %v",
					err,
				)
			}
		}

		items, err := f.service.List(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if len(items) != 0 {
			t.Fatal("unauthorized creation persisted an environment")
		}
	})

	t.Run("enforces_project_and_workspace_isolation", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		local := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"production",
		)

		sibling := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.siblingID,
			"production",
		)

		foreign := createTestEnvironment(
			t, ctx, f,
			f.outsiderID,
			f.otherWorkspaceID,
			f.otherProjectID,
			"production",
		)

		tests := []struct {
			name          string
			actorID       uuid.UUID
			workspaceID   uuid.UUID
			projectID     uuid.UUID
			environmentID uuid.UUID
			expectedErr   error
		}{
			{
				"sibling_environment",
				f.ownerID,
				f.workspaceID,
				f.projectID,
				environmentTestID(t, sibling),
				ErrNotFound,
			},
			{
				"foreign_environment",
				f.ownerID,
				f.workspaceID,
				f.projectID,
				environmentTestID(t, foreign),
				ErrNotFound,
			},
			{
				"foreign_project_in_authorized_workspace",
				f.ownerID,
				f.workspaceID,
				f.otherProjectID,
				environmentTestID(t, foreign),
				ErrNotFound,
			},
			{
				"reverse_workspace_mismatch",
				f.ownerID,
				f.otherWorkspaceID,
				f.projectID,
				environmentTestID(t, local),
				ErrNotFound,
			},
			{
				"unauthorized_workspace",
				f.adminID,
				f.otherWorkspaceID,
				f.otherProjectID,
				environmentTestID(t, foreign),
				workspaces.ErrAccessDenied,
			},
			{
				"outsider",
				f.outsiderID,
				f.workspaceID,
				f.projectID,
				environmentTestID(t, local),
				workspaces.ErrAccessDenied,
			},
			{
				"missing_environment",
				f.ownerID,
				f.workspaceID,
				f.projectID,
				uuid.New(),
				ErrNotFound,
			},
			{
				"missing_project",
				f.ownerID,
				f.workspaceID,
				uuid.New(),
				environmentTestID(t, local),
				ErrNotFound,
			},
			{
				"nil_project",
				f.ownerID,
				f.workspaceID,
				uuid.Nil,
				environmentTestID(t, local),
				ErrInvalidInput,
			},
			{
				"nil_environment",
				f.ownerID,
				f.workspaceID,
				f.projectID,
				uuid.Nil,
				ErrInvalidInput,
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				_, err := f.service.Get(
					ctx,
					test.actorID,
					test.workspaceID,
					test.projectID,
					test.environmentID,
				)

				if !errors.Is(err, test.expectedErr) {
					t.Fatalf(
						"expected %v, got %v",
						test.expectedErr,
						err,
					)
				}
			})
		}

		items, err := f.service.List(
			ctx,
			f.viewerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if len(items) != 1 || items[0].ID != local.ID {
			t.Fatalf(
				"unexpected project environments: %+v",
				items,
			)
		}

		_, err = f.service.Get(
			ctx,
			f.ownerID,
			f.otherWorkspaceID,
			f.otherProjectID,
			environmentTestID(t, foreign),
		)
		if err != nil {
			t.Fatalf(
				"authorized foreign workspace read failed: %v",
				err,
			)
		}
	})

	t.Run("enforces_project_scoped_slug_uniqueness", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		item := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"production",
		)

		input := CreateInput{
			Name: "Duplicate",
			Slug: " PRODUCTION ",
		}

		_, err := f.service.Create(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			input,
		)
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("expected conflict, got %v", err)
		}

		_, err = f.service.Archive(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			environmentTestID(t, item),
		)
		if err != nil {
			t.Fatal(err)
		}

		_, err = f.service.Create(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			input,
		)
		if !errors.Is(err, ErrConflict) {
			t.Fatal("archived environment slug was released")
		}

		_, err = f.service.Create(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.siblingID,
			input,
		)
		if err != nil {
			t.Fatalf(
				"same slug in another project rejected: %v",
				err,
			)
		}
	})

	t.Run("updates_environments_for_authorized_roles", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		item := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"development",
		)

		id := environmentTestID(t, item)

		roles := []struct {
			name string
			id   uuid.UUID
		}{
			{"owner", f.ownerID},
			{"admin", f.adminID},
			{"member", f.memberID},
		}

		for _, role := range roles {
			requestID := uuid.New()

			result, err := f.service.Update(
				logging.WithRequestID(ctx, requestID),
				role.id,
				f.workspaceID,
				f.projectID,
				id,
				UpdateInput{
					Name:        role.name,
					Slug:        role.name,
					Description: "Updated environment",
				},
			)
			if err != nil {
				t.Fatal(err)
			}

			if !result.Changed ||
				result.Environment.ID != item.ID ||
				result.Environment.Name != role.name ||
				result.Environment.Slug != role.name ||
				result.Environment.ProjectID != item.ProjectID {
				t.Fatalf(
					"unexpected update result: %+v",
					result,
				)
			}

			requireEnvironmentAuditEvent(
				t,
				ctx,
				client,
				id,
				f.workspaceID,
				role.id,
				requestID,
				audit.ActionEnvironmentUpdated,
			)
		}

		before, err := f.service.Get(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		unchanged, err := f.service.Update(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
			UpdateInput{
				Name:        before.Name,
				Slug:        before.Slug,
				Description: before.Description,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		if unchanged.Changed {
			t.Fatal("unchanged update reported a mutation")
		}

		requireEnvironmentState(
			t,
			before,
			unchanged.Environment,
		)

		requireEnvironmentAuditCount(
			t,
			ctx,
			client,
			id,
			4,
		)
	})

	t.Run("rejects_invalid_and_unauthorized_updates", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		item := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"development",
		)

		createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"production",
		)

		id := environmentTestID(t, item)

		before, err := f.service.Get(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		tests := []struct {
			name        string
			actorID     uuid.UUID
			projectID   uuid.UUID
			input       UpdateInput
			expectedErr error
		}{
			{
				"viewer",
				f.viewerID,
				f.projectID,
				UpdateInput{Name: "Updated", Slug: "updated"},
				workspaces.ErrAccessDenied,
			},
			{
				"outsider",
				f.outsiderID,
				f.projectID,
				UpdateInput{Name: "Updated", Slug: "updated"},
				workspaces.ErrAccessDenied,
			},
			{
				"wrong_project",
				f.ownerID,
				f.siblingID,
				UpdateInput{Name: "Updated", Slug: "updated"},
				ErrNotFound,
			},
			{
				"duplicate_slug",
				f.ownerID,
				f.projectID,
				UpdateInput{Name: "Updated", Slug: "production"},
				ErrConflict,
			},
			{
				"empty_name",
				f.ownerID,
				f.projectID,
				UpdateInput{Slug: "updated"},
				ErrInvalidInput,
			},
			{
				"invalid_slug",
				f.ownerID,
				f.projectID,
				UpdateInput{Name: "Updated", Slug: "invalid_slug"},
				ErrInvalidInput,
			},
			{
				"description_too_long",
				f.ownerID,
				f.projectID,
				UpdateInput{
					Name:        "Updated",
					Slug:        "updated",
					Description: strings.Repeat("a", 1001),
				},
				ErrInvalidInput,
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				_, err := f.service.Update(
					ctx,
					test.actorID,
					f.workspaceID,
					test.projectID,
					id,
					test.input,
				)

				if !errors.Is(err, test.expectedErr) {
					t.Fatalf(
						"expected %v, got %v",
						test.expectedErr,
						err,
					)
				}
			})
		}

		after, err := f.service.Get(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireEnvironmentState(t, before, after)

		requireEnvironmentAuditCount(
			t,
			ctx,
			client,
			id,
			1,
		)
	})

	t.Run("rejects_access_after_membership_revocation", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		item := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"production",
		)

		_, err := client.WorkspaceMembership.
			Delete().
			Where(
				workspacemembership.WorkspaceIDEQ(
					f.workspaceID,
				),
				workspacemembership.UserIDEQ(
					f.memberID,
				),
			).
			Exec(ctx)
		if err != nil {
			t.Fatal(err)
		}

		_, err = f.service.Get(
			ctx,
			f.memberID,
			f.workspaceID,
			f.projectID,
			environmentTestID(t, item),
		)
		if !errors.Is(err, workspaces.ErrAccessDenied) {
			t.Fatalf(
				"expected access denied, got %v",
				err,
			)
		}
	})
}
