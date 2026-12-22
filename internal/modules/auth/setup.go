package auth

import (
	"context"
	"database/sql"
	"errors"
	"net/mail"
	"regexp"
	"strings"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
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

func Setup(ctx context.Context, client *ent.Client, input SetupInput) error {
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

	user, err := tx.User.Create().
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
		SetUserID(user.ID).
		SetWorkspaceID(workspace.ID).
		SetRole(workspacemembership.RoleOwner).
		Save(ctx)
	if err != nil {
		return err
	}

	return tx.Commit()
}
