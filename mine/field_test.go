package main

import (
	"image"
	"testing"
)

// greens is the darkest and brightest green in a picture.
func greens(img *image.RGBA) (int, int) {
	least, most := 255, 0
	for i := 0; i < len(img.Pix); i += 4 {
		g := int(img.Pix[i+1])
		least, most = min(least, g), max(most, g)
	}
	return least, most
}

func TestFieldIsDarkAndDrawn(t *testing.T) {
	least, most := greens(drawField(96, 60, 0))
	// Text sits on it: never bright, never flat.
	if most > 60 || most-least < 8 {
		t.Errorf("green from %d to %d", least, most)
	}
}
