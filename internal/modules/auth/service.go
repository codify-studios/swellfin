package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/user"
	"github.com/codify-studios/swellfin/internal/platform/security"
	"github.com/google/uuid"
)

var ErrInvalidCredentials = errors.New("invalid credentials")

type Service struct {
	client    *ent.Client
	dummyHash string
}

func NewService(client *ent.Client) (*Service, error) {
	dummyHash, err := security.HashPassword(
		"swellfin-dummy-password-not-for-login",
	)
	if err != nil {
		return nil, err
	}

	return &Service{
		client:    client,
		dummyHash: dummyHash,
	}, nil
}

func (s *Service) Authenticate(
	ctx context.Context,
	email string,
	password string,
) (*ent.User, error) {
	email = strings.ToLower(strings.TrimSpace(email))

	if email == "" ||
		len(email) > 254 ||
		password == "" ||
		len(password) > security.MaxPasswordBytes {
		return nil, ErrInvalidCredentials
	}

	account, err := s.client.User.
		Query().
		Where(user.EmailEQ(email)).
		Only(ctx)

	if ent.IsNotFound(err) {
		_, verifyErr := security.VerifyPassword(
			password,
			s.dummyHash,
		)
		if verifyErr != nil {
			return nil, verifyErr
		}

		return nil, ErrInvalidCredentials
	}

	if err != nil {
		return nil, err
	}

	valid, err := security.VerifyPassword(
		password,
		account.PasswordHash,
	)
	if err != nil {
		return nil, err
	}

	if !valid || !account.IsActive {
		return nil, ErrInvalidCredentials
	}

	return account, nil
}

func (s *Service) CurrentUser(
	ctx context.Context,
	userID string,
) (*ent.User, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	account, err := s.client.User.Get(ctx, id)

	if ent.IsNotFound(err) {
		return nil, ErrInvalidCredentials
	}

	if err != nil {
		return nil, err
	}

	if !account.IsActive {
		return nil, ErrInvalidCredentials
	}

	return account, nil
}
