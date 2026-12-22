package projects

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateCreateInput(t *testing.T) {
	t.Run("normalizes input", func(t *testing.T) {
		input := CreateInput{
			Name:        "  My Backend  ",
			Slug:        "  My-Backend  ",
			Description: "  Backend service  ",
		}

		result, err := validateCreateInput(input)
		if err != nil {
			t.Fatal(err)
		}

		expected := CreateInput{
			Name:        "My Backend",
			Slug:        "my-backend",
			Description: "Backend service",
		}

		if result != expected {
			t.Errorf("expected %+v, got %+v", expected, result)
		}
	})

	t.Run("accepts empty description", func(t *testing.T) {
		_, err := validateCreateInput(CreateInput{
			Name: "Backend",
			Slug: "backend",
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	tests := []struct {
		name  string
		input CreateInput
	}{
		{
			name: "empty name",
			input: CreateInput{
				Slug: "backend",
			},
		},
		{
			name: "name too long",
			input: CreateInput{
				Name: strings.Repeat("a", 121),
				Slug: "backend",
			},
		},
		{
			name: "empty slug",
			input: CreateInput{
				Name: "Backend",
			},
		},
		{
			name: "slug too long",
			input: CreateInput{
				Name: "Backend",
				Slug: strings.Repeat("a", 64),
			},
		},
		{
			name: "slug with spaces",
			input: CreateInput{
				Name: "Backend",
				Slug: "my backend",
			},
		},
		{
			name: "invalid slug characters",
			input: CreateInput{
				Name: "Backend",
				Slug: "my_backend",
			},
		},
		{
			name: "leading hyphen",
			input: CreateInput{
				Name: "Backend",
				Slug: "-backend",
			},
		},
		{
			name: "trailing hyphen",
			input: CreateInput{
				Name: "Backend",
				Slug: "backend-",
			},
		},
		{
			name: "consecutive hyphens",
			input: CreateInput{
				Name: "Backend",
				Slug: "my--backend",
			},
		},
		{
			name: "description too long",
			input: CreateInput{
				Name:        "Backend",
				Slug:        "backend",
				Description: strings.Repeat("a", 1001),
			},
		},
		{
			name: "invalid UTF-8",
			input: CreateInput{
				Name: string([]byte{0xff}),
				Slug: "backend",
			},
		},
		{
			name: "null byte",
			input: CreateInput{
				Name: "Back\x00end",
				Slug: "backend",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := validateCreateInput(test.input)

			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf(
					"expected invalid input, got %v",
					err,
				)
			}
		})
	}
}
