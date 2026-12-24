package targets

import (
	"errors"
	"strings"
	"testing"
)

func TestProviderCatalog(t *testing.T) {
	providers := providerCatalog()

	if len(providers) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(providers))
	}

	seen := make(map[Provider]bool)

	for _, provider := range providers {
		if seen[provider.ID] {
			t.Fatalf("duplicate provider: %s", provider.ID)
		}

		seen[provider.ID] = true

		if provider.Name == "" || provider.Description == "" {
			t.Fatalf("missing metadata for provider %s", provider.ID)
		}
	}

	if !seen[ProviderDocker] || !seen[ProviderPodman] {
		t.Fatal("expected Docker and Podman providers")
	}

	providers[0].ID = "modified"

	if !isSupportedProvider(ProviderDocker) {
		t.Fatal("provider catalog was unexpectedly mutated")
	}

	for _, provider := range []Provider{
		"",
		"unknown",
		"compose",
		"kubernetes",
		"Docker",
		"docker ",
	} {
		if isSupportedProvider(provider) {
			t.Errorf("unexpected supported provider: %q", provider)
		}
	}
}

func TestValidateTargetCreateInput(t *testing.T) {
	for _, provider := range []Provider{ProviderDocker, ProviderPodman} {
		t.Run(string(provider), func(t *testing.T) {
			result, err := validateCreateInput(CreateInput{
				Name:        "  Test target  ",
				Slug:        "  TEST-TARGET  ",
				Description: "  Test description  ",
				Provider:    provider,
			})
			if err != nil {
				t.Fatal(err)
			}

			want := CreateInput{
				Name:        "Test target",
				Slug:        "test-target",
				Description: "Test description",
				Provider:    provider,
			}

			if result != want {
				t.Fatalf("got %+v, want %+v", result, want)
			}
		})
	}

	_, err := validateCreateInput(CreateInput{
		Name:     "Target",
		Slug:     "target",
		Provider: "kubernetes",
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
}

func TestValidateTargetUpdateInput(t *testing.T) {
	valid := UpdateInput{
		Name:        strings.Repeat("a", 120),
		Slug:        strings.Repeat("b", 63),
		Description: strings.Repeat("c", 1000),
	}

	if _, err := validateUpdateInput(valid); err != nil {
		t.Fatalf("valid boundary values rejected: %v", err)
	}

	tests := []struct {
		name  string
		input UpdateInput
	}{
		{"empty name", UpdateInput{Name: " ", Slug: "valid"}},
		{"long name", UpdateInput{Name: strings.Repeat("é", 61), Slug: "valid"}},
		{"empty slug", UpdateInput{Name: "Valid"}},
		{"long slug", UpdateInput{Name: "Valid", Slug: strings.Repeat("a", 64)}},
		{"invalid slug", UpdateInput{Name: "Valid", Slug: "not_valid"}},
		{"leading hyphen", UpdateInput{Name: "Valid", Slug: "-invalid"}},
		{"repeated hyphen", UpdateInput{Name: "Valid", Slug: "not--valid"}},
		{"long description", UpdateInput{Name: "Valid", Slug: "valid", Description: strings.Repeat("a", 1001)}},
		{"null in name", UpdateInput{Name: "invalid\x00", Slug: "valid"}},
		{"null in description", UpdateInput{Name: "Valid", Slug: "valid", Description: "invalid\x00"}},
		{"invalid UTF-8 name", UpdateInput{Name: string([]byte{0xff}), Slug: "valid"}},
		{"invalid UTF-8 description", UpdateInput{Name: "Valid", Slug: "valid", Description: string([]byte{0xff})}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := validateUpdateInput(tt.input)

			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}
