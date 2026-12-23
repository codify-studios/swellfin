package environments

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var slugPattern = regexp.MustCompile(
	`^[a-z0-9]+(-[a-z0-9]+)*$`,
)

func validateCreateInput(
	input CreateInput,
) (CreateInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Slug = strings.ToLower(
		strings.TrimSpace(input.Slug),
	)
	input.Description = strings.TrimSpace(
		input.Description,
	)

	if !utf8.ValidString(input.Name) ||
		!utf8.ValidString(input.Description) ||
		strings.ContainsRune(input.Name, 0) ||
		strings.ContainsRune(input.Description, 0) {
		return CreateInput{}, fmt.Errorf(
			"%w: invalid text",
			ErrInvalidInput,
		)
	}

	if input.Name == "" || len(input.Name) > 120 {
		return CreateInput{}, fmt.Errorf(
			"%w: name must contain between 1 and 120 bytes",
			ErrInvalidInput,
		)
	}

	if len(input.Slug) > 63 ||
		!slugPattern.MatchString(input.Slug) {
		return CreateInput{}, fmt.Errorf(
			"%w: invalid slug",
			ErrInvalidInput,
		)
	}

	if len(input.Description) > 1000 {
		return CreateInput{}, fmt.Errorf(
			"%w: description is too long",
			ErrInvalidInput,
		)
	}

	return input, nil
}
