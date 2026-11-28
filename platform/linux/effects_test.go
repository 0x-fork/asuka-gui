package linux_test

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// capture is a snapshot the host wrote and where the window's points are
// in it, found from the dump's green marker (40 points square).
type capture struct {
	img           image.Image
	scale, ox, oy float64
}

func readCapture(t *testing.T, path string, marker dumped) capture {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	green := func(r, g, b uint32) bool { return g > 200 && r < 60 && b < 60 }
	gb, ok := bbox(img, green)
	if !ok {
		t.Fatalf("%s: no green marker", path)
	}
	s := float64(gb.Dx()) / marker.w
	return capture{img, s, float64(gb.Min.X) - marker.x*s, float64(gb.Min.Y) - marker.y*s}
}

// at is the color at a point of v (ux, uy: points from its top left).
func (c capture) at(v dumped, ux, uy float64) (int, int, int) {
	r, g, b, _ := c.img.At(int(c.ox+(v.x+ux)*c.scale), int(c.oy+(v.y+uy)*c.scale)).RGBA()
	return int(r >> 8), int(g >> 8), int(b >> 8)
}

func sized(vs []dumped, w, h float64) []dumped {
	var out []dumped
	for _, v := range vs {
		if v.kind == "View" && v.w == w && v.h == h {
			out = append(out, v)
		}
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// Effects and materials as the Linux host draws them (testdata/effects.asuka):
// a color effect grays its red card, half as much once its amount is
// halved, and the card is red again once the effect is gone; an animated distortion draws its stripes differently a
// moment later; a layer effect's cells are each one color; a thin
// material blurs the stripes under it, their colors mixed across a
// boundary under it and not beside it, and a turned one blurs what's
// behind it turned back. At two pixels a point too; and
// without GL (GTK's cairo renderer) an effect's view shows its content as
// it is, and materials still blur.
func TestEffects(t *testing.T) {
	onLinux(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "app")
	buildApp(t, testdata(t, "effects.asuka"), exe)
	for _, c := range []struct {
		name string
		env  []string
		noGL bool
	}{
		{"gl", nil, false},
		{"scale2", []string{"GDK_SCALE=2"}, false},
		{"nogl", []string{"GDK_DEBUG=gl-disable", "GDK_DISABLE=gl"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			sub := filepath.Join(dir, c.name)
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			checkEffects(t, sub, exe, c.env, c.noGL)
		})
	}
}

func checkEffects(t *testing.T, dir, exe string, env []string, wantNoGL bool) {
	steps := []string{"wait:800ms", "snap:on"}
	for i := range 4 {
		steps = append(steps, "wait:300ms", fmt.Sprintf("snap:later%d", i))
	}
	steps = append(steps, "tap:Half gray", "wait:500ms", "snap:half", "tap:Effects off", "wait:500ms", "snap:off")
	d, log := scriptRun(t, dir, exe, env, steps...)
	t.Logf("%s", d["on"])
	vs := views(d["on"])
	markers, gray, wide, glass := sized(vs, 40, 40), sized(vs, 120, 40), sized(vs, 160, 40), sized(vs, 320, 60)
	if len(markers) < 1 || len(gray) != 3 || len(wide) != 3 || len(glass) != 1 {
		t.Fatalf("%d markers, %d 120x40 views, %d 160x40 views, %d materials:\n%s", len(markers), len(gray), len(wide), len(glass), d["on"])
	}
	on := readCapture(t, filepath.Join(dir, "on.png"), markers[0])
	var laters []capture
	for i := range 4 {
		laters = append(laters, readCapture(t, filepath.Join(dir, fmt.Sprintf("later%d.png", i)), markers[0]))
	}
	half := readCapture(t, filepath.Join(dir, "half.png"), markers[0])
	off := readCapture(t, filepath.Join(dir, "off.png"), markers[0])
	card, plain, wave, cells := gray[0], gray[2], wide[0], wide[1]
	red := func(r, g, b int) bool { return r > 200 && g < 60 && b < 60 }

	if r, g, b := on.at(plain, 60, 20); !red(r, g, b) {
		t.Errorf("the card without an effect isn't red: %d,%d,%d", r, g, b)
	}
	if r, g, b := off.at(card, 60, 20); !red(r, g, b) {
		t.Errorf("the effect turned off: its card isn't red again: %d,%d,%d", r, g, b)
	}
	for _, bad := range []string{"CRITICAL", "an effect didn't draw", "an effect doesn't run"} {
		if strings.Contains(log, bad) {
			t.Errorf("the app said %q:\n%s", bad, log)
		}
	}
	// gl_ready's: GDK has no GL here.
	noGL := strings.Contains(log, "an effect leaves its view's content as it is")
	if noGL != wantNoGL {
		t.Errorf("GL: the app says it has none: %v, want %v:\n%s", noGL, wantNoGL, log)
	}
	if noGL {
		// No GL: the content as it is, never blank.
		t.Logf("no GL: effects show their content as it is:\n%s", log)
		if r, g, b := on.at(card, 60, 20); !red(r, g, b) {
			t.Errorf("without GL, the effect's card isn't its content (red): %d,%d,%d", r, g, b)
		}
	} else {
		// Red's gray: 0.299 of it.
		if r, g, b := on.at(card, 60, 20); abs(r-g) > 8 || abs(g-b) > 8 || r < 55 || r > 100 {
			t.Errorf("the grayed card isn't gray: %d,%d,%d", r, g, b)
		}
		// Its amount halved (its uniforms only): half red, half its gray.
		if r, g, b := half.at(card, 60, 20); abs(r-165) > 15 || abs(g-38) > 15 || abs(b-38) > 15 {
			t.Errorf("the half grayed card is %d,%d,%d, want about 165,38,38", r, g, b)
		}
		// The wave moves with time: its stripes differ later (in one of
		// the later snapshots: a slow software renderer draws few frames).
		most, colored := 0, 0
		for i, later := range laters {
			diff := 0
			for y := 2.0; y < wave.h-2; y += 2 {
				for x := 2.0; x < wave.w-2; x += 2 {
					r1, g1, b1 := on.at(wave, x, y)
					r2, g2, b2 := later.at(wave, x, y)
					if abs(r1-r2)+abs(g1-g2)+abs(b1-b2) > 90 {
						diff++
					}
					if i == 0 && ((r1 > 200 && b1 < 60) || (b1 > 200 && r1 < 60)) {
						colored++
					}
				}
			}
			most = max(most, diff)
		}
		if most < 10 || colored < 200 {
			t.Errorf("the wave: at most %d of its points differ later, %d are its stripes' colors", most, colored)
		}
		// Each cell its center's color; the gradient across them.
		for _, x := range []float64{0, 60, 140} {
			a, _, _ := on.at(cells, x+3, 20)
			b, _, _ := on.at(cells, x+17, 20)
			if abs(a-b) > 4 {
				t.Errorf("a cell at %g isn't one color: %d, %d", x, a, b)
			}
		}
		if a, _, _ := on.at(cells, 10, 20); a > 40 {
			t.Errorf("the first cell isn't dark: %d", a)
		}
		if a, _, _ := on.at(cells, 150, 20); a < 210 {
			t.Errorf("the last cell isn't light: %d", a)
		}
	}

	// The material: its stripes are 40 points wide, red then blue. Under
	// it, blue reaches into the red stripe near their boundary, and red's
	// center is its tint over red; beside it (under its bottom), the stripes
	// are as they are.
	m := glass[0]
	r0, g0, b0 := on.at(m, 20, 30) // red's center, under the material
	r1, g1, b1 := on.at(m, 37, 30) // red, 3 points from blue
	r2, g2, b2 := on.at(m, 37, 90) // the same, beside the material
	r3, _, b3 := on.at(m, 43, 30)  // blue, 3 points from red
	r4, _, b4 := on.at(m, 60, 30)  // blue's center
	if r0 < 200 || g0 < 60 || b0 < 60 || g0 > 210 {
		t.Errorf("red under the material isn't tinted: %d,%d,%d", r0, g0, b0)
	}
	if b1-b0 < 15 || r1 > r0-10 {
		t.Errorf("under the material, red near blue isn't mixed with it: %d,%d,%d (red's center %d,%d,%d)", r1, g1, b1, r0, g0, b0)
	}
	if !red(r2, g2, b2) {
		t.Errorf("beside the material, the stripes are blurred: %d,%d,%d", r2, g2, b2)
	}
	if r3-r4 < 15 || b3 > b4-10 {
		t.Errorf("under the material, blue near red isn't mixed with it: red %d, blue %d (blue's center %d, %d)", r3, b3, r4, b4)
	}
	// The turned material: its tint (regular's, 0.7 white) over the
	// stripes, turned back (not a renderer's sign of a transform it can't
	// draw, hot pink).
	turned := sized(vs, 100, 36)
	if len(turned) != 1 {
		t.Fatalf("%d turned materials", len(turned))
	}
	if r, g, b := on.at(turned[0], 50, 18); abs(g-178) > 14 || r+b < 400 {
		t.Errorf("the turned material isn't its tint over the stripes: %d,%d,%d", r, g, b)
	}
}
