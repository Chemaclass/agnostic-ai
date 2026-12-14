package adapters

import (
	"slices"
	"testing"
)

func TestTargetMarkers_ReturnsACopy(t *testing.T) {
	first := TargetMarkers("claude")
	if len(first) == 0 {
		t.Fatal("claude has no markers")
	}
	want := slices.Clone(first)
	first[0] = "changed"
	if got := TargetMarkers("claude"); !slices.Equal(got, want) {
		t.Errorf("markers changed through the returned slice: got %v, want %v", got, want)
	}
}

func TestTargetMarkers_UnknownToolHasNone(t *testing.T) {
	if got := TargetMarkers("no-such-tool"); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}

func TestMarkedTargets_AreSortedRegisteredTargetsWithMarkers(t *testing.T) {
	names := MarkedTargets()
	if !slices.IsSorted(names) {
		t.Errorf("names are not sorted: %v", names)
	}
	for _, name := range names {
		if _, ok := Get(name); !ok {
			t.Errorf("%q has markers but is not a registered target", name)
		}
		if len(TargetMarkers(name)) == 0 {
			t.Errorf("%q is listed without markers", name)
		}
	}
	if len(names) == 0 {
		t.Error("no tool has markers")
	}
}
