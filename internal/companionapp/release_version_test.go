package companionapp

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestCachedUpgradeOffer_DailyChecksAndPromptsIncludeOfflineFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.json")
	now := time.Now()
	calls := 0
	fetch := func(string) (upgradeOffer, error) {
		calls++
		return upgradeOffer{Latest: "0.82.0"}, nil
	}
	offer, err := cachedUpgradeOfferAt(path, "0.81.0", now, fetch)
	if err != nil || offer.Latest != "0.82.0" {
		t.Fatalf("offer %v, error %v", offer, err)
	}
	offer, err = cachedUpgradeOfferAt(path, "0.81.0", now.Add(time.Hour), fetch)
	if err != nil || offer.Latest != "" || calls != 1 {
		t.Errorf("repeated offer %v, calls %d, error %v", offer, calls, err)
	}
	_, err = cachedUpgradeOfferAt(path, "0.81.0", now.Add(25*time.Hour), func(string) (upgradeOffer, error) { calls++; return upgradeOffer{}, errors.New("offline") })
	if err == nil {
		t.Error("offline check did not fail")
	}
	offer, err = cachedUpgradeOfferAt(path, "0.81.0", now.Add(26*time.Hour), fetch)
	if err != nil || offer.Latest != "" || calls != 2 {
		t.Errorf("offline retry %v, calls %d, error %v", offer, calls, err)
	}
}

func TestNewerStableRelease_RefusesDevelopmentAndDowngrades(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{
		{"0.82.0", "0.81.0", true}, {"0.81.0", "0.81.0", false}, {"0.81.0", "0.82.0", false}, {"0.82.0-rc1", "0.81.0", false}, {"0.82.0", "(devel)", false},
	} {
		if got := NewerStableRelease(tc.latest, tc.current); got != tc.want {
			t.Errorf("%s > %s = %v", tc.latest, tc.current, got)
		}
	}
}
