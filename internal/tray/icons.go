package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

type iconState int

const (
	iconOffline     iconState = iota // daemon not reachable
	iconConnected                    // protected by the VPN
	iconBusy                         // connecting / paused
	iconBlocked                      // VPN off, firewall blocking
	iconUnprotected                  // VPN off and firewall off
)

var iconColors = map[iconState]color.NRGBA{
	iconOffline:     {0x86, 0x8e, 0x96, 0xff},
	iconConnected:   {0x2f, 0xb3, 0x4e, 0xff},
	iconBusy:        {0xe0, 0x9f, 0x1f, 0xff},
	iconBlocked:     {0x4c, 0x6e, 0xf5, 0xff},
	iconUnprotected: {0xe0, 0x31, 0x31, 0xff},
}

// insideShield reports whether (x, y) in [0,1]² lies inside a shield shape.
func insideShield(x, y float64) bool {
	if y < 0.08 || y > 0.94 {
		return false
	}
	dx := math.Abs(x - 0.5)
	half := 0.40
	if y > 0.45 { // curved sides meeting in a point
		t := (y - 0.45) / 0.49
		half *= 1 - t*t
	}
	if y < 0.14 && dx < 0.18 && y < 0.08+0.05*(1-dx/0.18) { // dip in the top edge
		return false
	}
	return dx <= half
}

// segDist is the distance from p to the segment a-b.
func segDist(px, py, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	t := ((px-ax)*vx + (py-ay)*vy) / (vx*vx + vy*vy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(px-(ax+t*vx), py-(ay+t*vy))
}

// glyph marks each state with a shape, so it never depends on colour alone.
func glyph(s iconState, x, y float64) bool {
	const w = 0.055
	switch s {
	case iconConnected: // check mark
		return segDist(x, y, 0.33, 0.47, 0.46, 0.61) < w || segDist(x, y, 0.46, 0.61, 0.68, 0.34) < w
	case iconBusy: // pause bars
		return segDist(x, y, 0.42, 0.31, 0.42, 0.60) < w || segDist(x, y, 0.58, 0.31, 0.58, 0.60) < w
	case iconBlocked: // bar: traffic blocked
		return segDist(x, y, 0.33, 0.46, 0.67, 0.46) < w
	case iconUnprotected: // exclamation mark
		return segDist(x, y, 0.5, 0.26, 0.5, 0.52) < w || math.Hypot(x-0.5, y-0.66) < w*1.2
	}
	return false
}

// renderIcon draws a 64×64 shield in the state's colour with a darker
// outline and a white symbol, anti-aliased by 4×4 supersampling.
func renderIcon(s iconState) []byte {
	const n, ss = 64, 4
	fill := iconColors[s]
	edge := color.NRGBA{fill.R / 2, fill.G / 2, fill.B / 2, 0xff}
	white := color.NRGBA{0xff, 0xff, 0xff, 0xff}
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for py := 0; py < n; py++ {
		for px := 0; px < n; px++ {
			var r, g, b, in int
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/ss) / n
					y := (float64(py) + (float64(sy)+0.5)/ss) / n
					if !insideShield(x, y) {
						continue
					}
					in++
					c := edge
					switch {
					case glyph(s, x, y):
						c = white
					case insideShield(0.5+(x-0.5)*1.12, 0.5+(y-0.5)*1.10):
						c = fill
					}
					r, g, b = r+int(c.R), g+int(c.G), b+int(c.B)
				}
			}
			if in == 0 {
				continue
			}
			img.SetNRGBA(px, py, color.NRGBA{uint8(r / in), uint8(g / in), uint8(b / in), uint8(255 * in / (ss * ss))})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
