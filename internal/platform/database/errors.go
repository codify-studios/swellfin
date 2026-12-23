package database

import (
	"errors"
	"strings"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
)

func IsConstraintError(err error) bool {
	if err == nil {
		return false
	}

	if ent.IsConstraintError(err) {
		return true
	}

	var state interface {
		SQLState() string
	}

	if !errors.As(err, &state) {
		return false
	}

	return strings.HasPrefix(
		state.SQLState(),
		"23",
	)
}
