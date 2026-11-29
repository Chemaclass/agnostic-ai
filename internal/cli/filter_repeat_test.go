package cli

import (
	"slices"
	"testing"
)

func TestFilterTargets_ATargetNamedTwiceRunsOnce(t *testing.T) {
	got, err := filterTargets([]string{"claude", "cursor"}, []string{"cursor", "claude", "cursor"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"cursor", "claude"}; !slices.Equal(got, want) {
		t.Errorf("filterTargets = %v, want %v", got, want)
	}
	got, err = filterTargets([]string{"claude", "claude", "cursor"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"claude", "cursor"}; !slices.Equal(got, want) {
		t.Errorf("filterTargets = %v, want %v", got, want)
	}
}
