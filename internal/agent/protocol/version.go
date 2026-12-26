package protocol

import "errors"

type Version uint16

const (
	Version1 Version = 1

	CurrentVersion Version = Version1

	MaxOfferedVersions = 8
)

var (
	ErrInvalidVersionOffer = errors.New(
		"invalid protocol version offer",
	)

	ErrUnsupportedVersion = errors.New(
		"unsupported agent protocol version",
	)
)

// SupportedVersions returns the protocol versions understood
// by this implementation.
func SupportedVersions() []Version {
	return []Version{
		Version1,
	}
}

func IsSupportedVersion(version Version) bool {
	for _, supported := range SupportedVersions() {
		if version == supported {
			return true
		}
	}

	return false
}

// NegotiateVersion selects the highest protocol version supported
// by both the agent and the server.
func NegotiateVersion(
	offered []Version,
) (Version, error) {
	if len(offered) == 0 ||
		len(offered) > MaxOfferedVersions {
		return 0, ErrInvalidVersionOffer
	}

	seen := make(map[Version]struct{}, len(offered))

	var selected Version

	for _, version := range offered {
		if version == 0 {
			return 0, ErrInvalidVersionOffer
		}

		if _, exists := seen[version]; exists {
			return 0, ErrInvalidVersionOffer
		}

		seen[version] = struct{}{}

		if IsSupportedVersion(version) &&
			version > selected {
			selected = version
		}
	}

	if selected == 0 {
		return 0, ErrUnsupportedVersion
	}

	return selected, nil
}
