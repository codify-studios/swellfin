package security

import (
	"errors"
	"unicode/utf8"

	"github.com/alexedwards/argon2id"
)

const (
	MinPasswordLength = 8
	MaxPasswordBytes  = 1024
)

var (
	ErrInvalidPassword  = errors.New("invalid password")
	ErrPasswordTooShort = errors.New("password is too short")
	ErrPasswordTooLong  = errors.New("password is too long")
)

var passwordParams = &argon2id.Params{
	Memory:      64 * 1024,
	Iterations:  3,
	Parallelism: 2,
	SaltLength:  16,
	KeyLength:   32,
}

func HashPassword(password string) (string, error) {
	if !utf8.ValidString(password) {
		return "", ErrInvalidPassword
	}

	if len(password) > MaxPasswordBytes {
		return "", ErrPasswordTooLong
	}

	if utf8.RuneCountInString(password) < MinPasswordLength {
		return "", ErrPasswordTooShort
	}

	return argon2id.CreateHash(password, passwordParams)
}

func VerifyPassword(password, hash string) (bool, error) {
	if !utf8.ValidString(password) || len(password) > MaxPasswordBytes {
		return false, nil
	}

	return argon2id.ComparePasswordAndHash(password, hash)
}
