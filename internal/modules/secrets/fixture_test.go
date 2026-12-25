package secrets

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/environment"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secret"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secretversion"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/user"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspace"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/security"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

type secretFixture struct {
	ctx     context.Context
	client  *ent.Client
	service *Service

	provider *encryption.LocalProvider
	crypto   *encryption.Service

	workspace    Scope
	environment  Scope
	sibling      Scope
	otherProject Scope
	foreign      Scope

	ownerID    uuid.UUID
	adminID    uuid.UUID
	memberID   uuid.UUID
	viewerID   uuid.UUID
	outsiderID uuid.UUID
}

func newSecretFixture(t *testing.T) secretFixture {
	t.Helper()

	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")

	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)

	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("secret tests require swellfin_test database")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		90*time.Second,
	)
	t.Cleanup(cancel)

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal("could not open secret test database")
	}

	t.Cleanup(func() {
		store.Close()
	})

	provider, cryptoService := newSecretTestEncryption(t)

	workspaceID := uuid.New()
	foreignWorkspaceID := uuid.New()
	projectID := uuid.New()

	f := secretFixture{
		ctx:      ctx,
		client:   store.Client,
		service:  NewService(store.Client, cryptoService),
		provider: provider,
		crypto:   cryptoService,

		workspace: Scope{
			WorkspaceID: workspaceID,
		},

		environment: Scope{
			WorkspaceID:   workspaceID,
			ProjectID:     projectID,
			EnvironmentID: uuid.New(),
		},

		sibling: Scope{
			WorkspaceID:   workspaceID,
			ProjectID:     projectID,
			EnvironmentID: uuid.New(),
		},

		otherProject: Scope{
			WorkspaceID:   workspaceID,
			ProjectID:     uuid.New(),
			EnvironmentID: uuid.New(),
		},

		foreign: Scope{
			WorkspaceID:   foreignWorkspaceID,
			ProjectID:     uuid.New(),
			EnvironmentID: uuid.New(),
		},

		ownerID:    uuid.New(),
		adminID:    uuid.New(),
		memberID:   uuid.New(),
		viewerID:   uuid.New(),
		outsiderID: uuid.New(),
	}

	t.Cleanup(func() {
		cleanupSecretFixture(t, f)
	})

	hash, err := security.HashPassword(
		"integration-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	err = database.WithTx(
		ctx,
		f.client,
		func(tx *ent.Client) error {
			for _, id := range []uuid.UUID{
				f.ownerID,
				f.adminID,
				f.memberID,
				f.viewerID,
				f.outsiderID,
			} {
				_, err := tx.User.Create().
					SetID(id).
					SetEmail(id.String() + "@example.com").
					SetDisplayName("Secret Integration Test").
					SetPasswordHash(hash).
					Save(ctx)
				if err != nil {
					return err
				}
			}

			for _, id := range []uuid.UUID{
				workspaceID,
				foreignWorkspaceID,
			} {
				_, err := tx.Workspace.Create().
					SetID(id).
					SetName("Secret Integration Test").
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
				{
					f.ownerID,
					workspaceID,
					workspacemembership.RoleOwner,
				},
				{
					f.adminID,
					workspaceID,
					workspacemembership.RoleAdmin,
				},
				{
					f.memberID,
					workspaceID,
					workspacemembership.RoleMember,
				},
				{
					f.viewerID,
					workspaceID,
					workspacemembership.RoleViewer,
				},
				{
					f.outsiderID,
					foreignWorkspaceID,
					workspacemembership.RoleOwner,
				},
				{
					f.ownerID,
					foreignWorkspaceID,
					workspacemembership.RoleAdmin,
				},
			}

			for _, membership := range memberships {
				_, err := tx.WorkspaceMembership.
					Create().
					SetUserID(membership.userID).
					SetWorkspaceID(membership.workspaceID).
					SetRole(membership.role).
					Save(ctx)
				if err != nil {
					return err
				}
			}

			for _, scope := range []Scope{
				f.environment,
				f.otherProject,
				f.foreign,
			} {
				_, err := tx.Project.Create().
					SetID(scope.ProjectID).
					SetWorkspaceID(scope.WorkspaceID).
					SetName("Secret Integration Test").
					SetSlug("test-" + scope.ProjectID.String()).
					Save(ctx)
				if err != nil {
					return err
				}
			}

			for _, scope := range []Scope{
				f.environment,
				f.sibling,
				f.otherProject,
				f.foreign,
			} {
				_, err := tx.Environment.Create().
					SetID(scope.EnvironmentID).
					SetProjectID(scope.ProjectID).
					SetName("Secret Integration Test").
					SetSlug("test-" + scope.EnvironmentID.String()).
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

func newSecretTestEncryption(
	t *testing.T,
) (*encryption.LocalProvider, *encryption.Service) {
	t.Helper()

	key := make([]byte, encryption.KeyBytes)
	defer clear(key)

	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}

	data, err := json.Marshal(encryption.Keyring{
		FormatVersion: 1,
		KeyID:         "test-" + uuid.New().String(),
		ActiveVersion: 1,
		Keys: []encryption.KeyringEntry{
			{
				Version: 1,
				Key:     base64.StdEncoding.EncodeToString(key),
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	defer clear(data)

	provider, err := encryption.ParseLocalProvider(data)
	if err != nil {
		t.Fatal(err)
	}

	service, err := encryption.NewService(provider)
	if err != nil {
		t.Fatal(err)
	}

	return provider, service
}

func cleanupSecretFixture(
	t *testing.T,
	f secretFixture,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)
	defer cancel()

	workspaceIDs := []uuid.UUID{
		f.workspace.WorkspaceID,
		f.foreign.WorkspaceID,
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
			name: "audit events",
			run: f.client.AuditEvent.Delete().
				Where(
					auditevent.WorkspaceIDIn(workspaceIDs...),
				).
				Exec,
		},
		{
			name: "secret versions",
			run: f.client.SecretVersion.Delete().
				Where(
					secretversion.HasSecretWith(
						secret.WorkspaceIDIn(workspaceIDs...),
					),
				).
				Exec,
		},
		{
			name: "secrets",
			run: f.client.Secret.Delete().
				Where(
					secret.WorkspaceIDIn(workspaceIDs...),
				).
				Exec,
		},
		{
			name: "environments",
			run: f.client.Environment.Delete().
				Where(
					environment.HasProjectWith(
						project.WorkspaceIDIn(workspaceIDs...),
					),
				).
				Exec,
		},
		{
			name: "projects",
			run: f.client.Project.Delete().
				Where(
					project.WorkspaceIDIn(workspaceIDs...),
				).
				Exec,
		},
		{
			name: "memberships",
			run: f.client.WorkspaceMembership.Delete().
				Where(
					workspacemembership.WorkspaceIDIn(workspaceIDs...),
				).
				Exec,
		},
		{
			name: "workspaces",
			run: f.client.Workspace.Delete().
				Where(workspace.IDIn(workspaceIDs...)).
				Exec,
		},
		{
			name: "users",
			run: f.client.User.Delete().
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

func createTestSecret(
	t *testing.T,
	f secretFixture,
	actorID uuid.UUID,
	scope Scope,
	name string,
	value []byte,
) Summary {
	t.Helper()

	result, err := f.service.Create(
		f.ctx,
		actorID,
		scope,
		CreateInput{
			Name:  name,
			Value: value,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return result
}

func secretTestID(
	t *testing.T,
	item Summary,
) uuid.UUID {
	t.Helper()

	id, err := uuid.Parse(item.ID)

	if err != nil || id == uuid.Nil {
		t.Fatal("invalid secret ID")
	}

	return id
}

func requireSecretError(
	t *testing.T,
	err error,
	expected error,
) {
	t.Helper()

	if !errors.Is(err, expected) {
		t.Fatalf(
			"expected %v, got %v",
			expected,
			err,
		)
	}
}

func getTestSecret(
	t *testing.T,
	f secretFixture,
	scope Scope,
	id uuid.UUID,
) Summary {
	t.Helper()

	result, err := f.service.Get(
		f.ctx,
		f.ownerID,
		scope,
		id,
	)

	requireSecretError(t, err, nil)

	return result
}

func getStoredVersions(
	t *testing.T,
	f secretFixture,
	id uuid.UUID,
) []*ent.SecretVersion {
	t.Helper()

	versions, err := f.client.SecretVersion.
		Query().
		Where(secretversion.SecretIDEQ(id)).
		Order(secretversion.ByVersion()).
		All(f.ctx)

	requireSecretError(t, err, nil)

	return versions
}

func storedEnvelope(
	record *ent.SecretVersion,
) encryption.Envelope {
	return encryption.Envelope{
		FormatVersion: record.FormatVersion,
		Algorithm:     record.Algorithm,
		Ciphertext:    record.Ciphertext,
		WrappedKey: encryption.WrappedKey{
			Ref: encryption.KeyRef{
				Provider: record.KeyProvider,
				KeyID:    record.KeyID,
			},
			Version:    uint32(record.KeyVersion),
			Ciphertext: record.WrappedKey,
		},
	}
}

func requireVersionValue(
	t *testing.T,
	f secretFixture,
	scope Scope,
	record *ent.SecretVersion,
	expected []byte,
) {
	t.Helper()

	binding := encryption.Binding{
		WorkspaceID:   scope.WorkspaceID,
		EnvironmentID: scope.EnvironmentID,
		SecretID:      record.SecretID,
		VersionID:     record.ID,
	}

	value, err := f.crypto.Open(
		f.ctx,
		binding,
		storedEnvelope(record),
	)

	defer clear(value)

	if err != nil || !bytes.Equal(value, expected) {
		t.Fatal("stored secret value does not match")
	}
}

func requireSecretAuditCount(
	t *testing.T,
	f secretFixture,
	id uuid.UUID,
	expected int,
) {
	t.Helper()

	count, err := f.client.AuditEvent.
		Query().
		Where(
			auditevent.ResourceIDEQ(id),
			auditevent.ResourceTypeEQ(
				string(audit.ResourceSecret),
			),
		).
		Count(f.ctx)

	requireSecretError(t, err, nil)

	if count != expected {
		t.Fatalf(
			"expected %d audit events, got %d",
			expected,
			count,
		)
	}
}

func requireSecretAuditEvent(
	t *testing.T,
	f secretFixture,
	scope Scope,
	id uuid.UUID,
	actorID uuid.UUID,
	requestID uuid.UUID,
	action audit.Action,
) {
	t.Helper()

	count, err := f.client.AuditEvent.
		Query().
		Where(
			auditevent.WorkspaceIDEQ(scope.WorkspaceID),
			auditevent.ResourceIDEQ(id),
			auditevent.ResourceTypeEQ(
				string(audit.ResourceSecret),
			),
			auditevent.ActorIDEQ(actorID),
			auditevent.ActorTypeEQ(auditevent.ActorTypeUser),
			auditevent.RequestIDEQ(requestID),
			auditevent.ActionEQ(string(action)),
			auditevent.OutcomeEQ(auditevent.OutcomeSuccess),
		).
		Count(f.ctx)

	requireSecretError(t, err, nil)

	if count != 1 {
		t.Fatalf(
			"expected one correlated %s audit event",
			action,
		)
	}
}
