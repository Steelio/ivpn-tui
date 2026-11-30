package tray

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"testing"
)

func TestIconsDecode(t *testing.T) {
	sheet := image.NewNRGBA(image.Rect(0, 0, 64*5+40, 64))
	for s := iconOffline; s <= iconUnprotected; s++ {
		img, err := png.Decode(bytes.NewReader(renderIcon(s)))
		if err != nil || img.Bounds().Dx() != 64 {
			t.Fatalf("icon %d: %v", s, err)
		}
		// centre pixel carries the state colour
		if r, g, b, _ := img.At(20, 20).RGBA(); uint8(r>>8) != iconColors[s].R || uint8(g>>8) != iconColors[s].G || uint8(b>>8) != iconColors[s].B {
			t.Errorf("icon %d centre colour wrong", s)
		}
		draw.Draw(sheet, image.Rect(int(s)*74, 0, int(s)*74+64, 64), img, image.Point{}, draw.Over)
	}
	if out := os.Getenv("ICON_SHEET"); out != "" {
		f, _ := os.Create(out)
		png.Encode(f, sheet)
		f.Close()
	}
}
