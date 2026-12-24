//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

import "testing"

func TestPointsWindow_CountsItsPlaceAndSizeAsItsPageDoes(t *testing.T) {
	for _, tt := range []struct {
		name                   string
		pixels, zoom           float64
		wantX, wantY, wantSide int
	}{
		{"100%", 1, 1, 1163, 663, 432},
		{"200%", 2, 1, 2326, 1326, 432},
		{"150% as a zoom of the page", 1, 1.5, 1745, 995, 648},
		{"250% as both", 2, 1.25, 2908, 1658, 540},
	} {
		t.Run(tt.name, func(t *testing.T) {
			native := newFakeWindow()
			window := pointsWindow{native, func() (float64, float64) { return tt.pixels, tt.zoom }}

			window.SetPosition(1163, 663)
			window.SetSize(432, 432)

			if x, y := native.Position(); x != tt.wantX || y != tt.wantY {
				t.Errorf("moved to pixel (%d, %d), want (%d, %d)", x, y, tt.wantX, tt.wantY)
			}
			if width, height := native.Size(); width != tt.wantSide || height != tt.wantSide {
				t.Errorf("sized to %dx%d, want %d", width, height, tt.wantSide)
			}
			if x, y := window.Position(); x != 1163 || y != 663 {
				t.Errorf("says it is at (%d, %d), want (1163, 663)", x, y)
			}
			if width, height := window.Size(); width != 432 || height != 432 {
				t.Errorf("says it is %dx%d, want 432x432", width, height)
			}
		})
	}
}
