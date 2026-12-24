//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

import "testing"

func TestPointsWindow_CountsItsPlaceAsGTKCountsTheScreens(t *testing.T) {
	native := newFakeWindow()
	window := pointsWindow{native, func() int { return 2 }}

	window.SetPosition(1804, 964)

	if x, y := native.Position(); x != 3608 || y != 1928 {
		t.Errorf("moved to pixel (%d, %d), want (3608, 1928)", x, y)
	}
	if x, y := window.Position(); x != 1804 || y != 964 {
		t.Errorf("says it is at (%d, %d), want (1804, 964)", x, y)
	}
}
