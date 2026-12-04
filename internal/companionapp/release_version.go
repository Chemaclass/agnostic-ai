package companionapp

import (
	"strings"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func StableRelease(version string) bool {
	_, ok := StableReleaseVersion(version)
	return ok
}

// StableReleaseVersion is version as X.Y.Z when it names a stable
// release, not a dev, snapshot, or pre-release build.
func StableReleaseVersion(version string) (string, bool) {
	r, err := config.ParseRequirement(version)
	if err != nil {
		return "", false
	}
	if allowed, stable := r.Allows(version); allowed && stable {
		return r.String(), true
	}
	return "", false
}

func NewerStableRelease(latest, current string) bool {
	if !StableRelease(latest) || !StableRelease(current) {
		return false
	}
	r, err := config.ParseRequirement("<" + strings.TrimPrefix(latest, "v"))
	if err != nil {
		return false
	}
	allowed, _ := r.Allows(current)
	return allowed
}

func FetchUpgradeOffer(current string) (Offer, error) {
	latest, err := FetchLatestRelease(2 * time.Second)
	if err != nil {
		return upgradeOffer{}, err
	}
	return upgradeOffer{Latest: strings.TrimPrefix(latest, "v")}, nil
}
