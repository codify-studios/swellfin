package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

type SetupInput struct {
	Email         string
	DisplayName   string
	Password      string
	WorkspaceName string
	WorkspaceSlug string
}

var slugPattern = regexp.MustCompile(
	`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`,
)

func Setup(
	ctx context.Context,
	client *ent.Client,
	input SetupInput,
) error {
	if logging.RequestID(ctx) == uuid.Nil {
		ctx = logging.WithRequestID(
			ctx,
			uuid.New(),
		)
	}

	email := strings.ToLower(strings.TrimSpace(input.Email))
	name := strings.TrimSpace(input.DisplayName)
	workspaceName := strings.TrimSpace(input.WorkspaceName)
	slug := strings.ToLower(strings.TrimSpace(input.WorkspaceSlug))

	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 {
		return errors.New("invalid email address")
	}

	if name == "" || len(name) > 120 {
		return errors.New("invalid display name")
	}

	if workspaceName == "" || len(workspaceName) > 120 {
		return errors.New("invalid workspace name")
	}

	if !slugPattern.MatchString(slug) {
		return errors.New("invalid workspace slug")
	}

	hash, err := security.HashPassword(input.Password)
	if err != nil {
		return err
	}

	tx, err := client.BeginTx(ctx, &sql.TxOptions{
		Isolation: sql.LevelSerializable,
	})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	exists, err := tx.User.Query().Exist(ctx)
	if err != nil {
		return err
	}

	if exists {
		return errors.New("swellfin has already been initialized")
	}

	account, err := tx.User.Create().
		SetEmail(email).
		SetDisplayName(name).
		SetPasswordHash(hash).
		Save(ctx)
	if err != nil {
		return err
	}

	workspace, err := tx.Workspace.Create().
		SetName(workspaceName).
		SetSlug(slug).
		Save(ctx)
	if err != nil {
		return err
	}

	_, err = tx.WorkspaceMembership.Create().
		SetUserID(account.ID).
		SetWorkspaceID(workspace.ID).
		SetRole(workspacemembership.RoleOwner).
		Save(ctx)
	if err != nil {
		return err
	}

	auditService := audit.NewService(tx.Client())

	err = auditService.Record(ctx, audit.Event{
		WorkspaceID:  workspace.ID,
		ActorType:    auditevent.ActorTypeSystem,
		Action:       audit.ActionSetupCompleted,
		ResourceType: audit.ResourceUser,
		ResourceID:   account.ID,
		Outcome:      auditevent.OutcomeSuccess,
	})
	if err != nil {
		return fmt.Errorf(
			"audit initial setup: %w",
			err,
		)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf(
			"commit initial setup: %w",
			err,
		)
	}

	slog.InfoContext(
		ctx,
		"initial setup completed",
		"workspace_id", workspace.ID.String(),
		"owner_id", account.ID.String(),
	)

	return nil
}
