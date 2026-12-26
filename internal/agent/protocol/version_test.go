package protocol

import (
	"errors"
	"testing"
)

func TestNegotiateVersion(t *testing.T) {
	tests := []struct {
		name    string
		offered []Version
		want    Version
		wantErr error
	}{
		{
			name:    "supported version",
			offered: []Version{Version1},
			want:    Version1,
		},
		{
			name:    "mixed versions",
			offered: []Version{3, 2, Version1},
			want:    Version1,
		},
		{
			name:    "unordered versions",
			offered: []Version{2, Version1, 3},
			want:    Version1,
		},
		{
			name:    "maximum number of versions",
			offered: []Version{8, 7, 6, 5, 4, 3, 2, 1},
			want:    Version1,
		},
		{
			name:    "unsupported version",
			offered: []Version{2, 3},
			wantErr: ErrUnsupportedVersion,
		},
		{
			name:    "missing versions",
			wantErr: ErrInvalidVersionOffer,
		},
		{
			name:    "empty versions",
			offered: []Version{},
			wantErr: ErrInvalidVersionOffer,
		},
		{
			name:    "zero version",
			offered: []Version{0},
			wantErr: ErrInvalidVersionOffer,
		},
		{
			name:    "mixed valid and zero version",
			offered: []Version{Version1, 0},
			wantErr: ErrInvalidVersionOffer,
		},
		{
			name:    "duplicate supported version",
			offered: []Version{Version1, Version1},
			wantErr: ErrInvalidVersionOffer,
		},
		{
			name:    "duplicate unsupported version",
			offered: []Version{Version1, 2, 2},
			wantErr: ErrInvalidVersionOffer,
		},
		{
			name:    "too many versions",
			offered: []Version{1, 2, 3, 4, 5, 6, 7, 8, 9},
			wantErr: ErrInvalidVersionOffer,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NegotiateVersion(tt.offered)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf(
					"expected error %v, got %v",
					tt.wantErr,
					err,
				)
			}

			if got != tt.want {
				t.Errorf(
					"expected version %d, got %d",
					tt.want,
					got,
				)
			}
		})
	}
}

func TestSupportedVersions(t *testing.T) {
	versions := SupportedVersions()

	if len(versions) == 0 {
		t.Fatal("expected supported versions")
	}

	if !IsSupportedVersion(CurrentVersion) {
		t.Fatal("current version must be supported")
	}

	if IsSupportedVersion(0) {
		t.Fatal("zero version must not be supported")
	}

	if IsSupportedVersion(65535) {
		t.Fatal("unknown version must not be supported")
	}

	// Changing the returned slice must not change
	// the supported versions of the implementation.
	versions[0] = 0

	if !IsSupportedVersion(Version1) {
		t.Fatal("supported versions were modified externally")
	}
}
