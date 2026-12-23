package environments

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateCreateInput(t *testing.T) {
	t.Run("normalizes_input", func(t *testing.T) {
		result, err := validateCreateInput(CreateInput{
			Name:        "  Production  ",
			Slug:        "  PRODUCTION-EU  ",
			Description: "  European production environment  ",
		})
		if err != nil {
			t.Fatal(err)
		}

		expected := CreateInput{
			Name:        "Production",
			Slug:        "production-eu",
			Description: "European production environment",
		}

		if result != expected {
			t.Fatalf(
				"expected %+v, got %+v",
				expected,
				result,
			)
		}
	})

	t.Run("accepts_empty_description", func(t *testing.T) {
		result, err := validateCreateInput(CreateInput{
			Name: "Development",
			Slug: "development",
		})
		if err != nil {
			t.Fatal(err)
		}

		if result.Description != "" {
			t.Fatal("expected empty description")
		}
	})

	t.Run("accepts_maximum_lengths", func(t *testing.T) {
		_, err := validateCreateInput(CreateInput{
			Name:        strings.Repeat("a", 120),
			Slug:        strings.Repeat("a", 63),
			Description: strings.Repeat("a", 1000),
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	tests := []struct {
		name   string
		mutate func(*CreateInput)
	}{
		{
			name: "empty_name",
			mutate: func(input *CreateInput) {
				input.Name = ""
			},
		},
		{
			name: "whitespace_name",
			mutate: func(input *CreateInput) {
				input.Name = "   "
			},
		},
		{
			name: "name_too_long",
			mutate: func(input *CreateInput) {
				input.Name = strings.Repeat("a", 121)
			},
		},
		{
			name: "empty_slug",
			mutate: func(input *CreateInput) {
				input.Slug = ""
			},
		},
		{
			name: "slug_too_long",
			mutate: func(input *CreateInput) {
				input.Slug = strings.Repeat("a", 64)
			},
		},
		{
			name: "slug_with_spaces",
			mutate: func(input *CreateInput) {
				input.Slug = "production eu"
			},
		},
		{
			name: "invalid_slug_characters",
			mutate: func(input *CreateInput) {
				input.Slug = "production_eu"
			},
		},
		{
			name: "leading_hyphen",
			mutate: func(input *CreateInput) {
				input.Slug = "-production"
			},
		},
		{
			name: "trailing_hyphen",
			mutate: func(input *CreateInput) {
				input.Slug = "production-"
			},
		},
		{
			name: "consecutive_hyphens",
			mutate: func(input *CreateInput) {
				input.Slug = "production--eu"
			},
		},
		{
			name: "description_too_long",
			mutate: func(input *CreateInput) {
				input.Description = strings.Repeat("a", 1001)
			},
		},
		{
			name: "invalid_UTF-8_name",
			mutate: func(input *CreateInput) {
				input.Name = string([]byte{0xff})
			},
		},
		{
			name: "invalid_UTF-8_slug",
			mutate: func(input *CreateInput) {
				input.Slug = string([]byte{0xff})
			},
		},
		{
			name: "invalid_UTF-8_description",
			mutate: func(input *CreateInput) {
				input.Description = string([]byte{0xff})
			},
		},
		{
			name: "null_byte_in_name",
			mutate: func(input *CreateInput) {
				input.Name = "production\x00"
			},
		},
		{
			name: "null_byte_in_description",
			mutate: func(input *CreateInput) {
				input.Description = "production\x00"
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := CreateInput{
				Name:        "Production",
				Slug:        "production",
				Description: "Production environment",
			}

			test.mutate(&input)

			_, err := validateCreateInput(input)

			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf(
					"expected ErrInvalidInput, got %v",
					err,
				)
			}
		})
	}
}
