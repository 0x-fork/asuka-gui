//go:build darwin

package mactest

import (
	"fmt"
	"testing"
)

// A view's effect: its content captured (top row first, at the window's
// scale) and drawn by the program into a Metal layer right above the
// view's, which hides its own content and casts its shadow; the view still
// takes clicks. A color effect follows its uniforms; an animated one draws
// on, on the shaders' clock; a layer effect samples where it likes; none
// gives the content back.
func TestVisualEffect(t *testing.T) {
	a := Run(t, `
		shader Grayscale(amount: float = 1) {
		  fn color(pos: vec2, color: vec4) -> vec4 {
		    let g = dot(color.rgb, vec3(0.299, 0.587, 0.114))
		    return vec4(mix(color.rgb, vec3(g), amount), color.a)
		  }
		}

		shader Wave(amplitude: float) {
		  fn distort(pos: vec2) -> vec2 = pos + vec2(sin(pos.y / 10 + time * 4) * amplitude, 0)
		}

		shader Cells(cell: float) {
		  fn layer(pos: vec2) -> vec4 = sample((floor(pos / cell) + 0.5) * cell)
		}

		component E {
		  state on = true
		  state gray = 1.0
		  state taps = 0
		  Column {
		    padding: 20; gap: 12; align: .start
		    Text("log:{taps}")
		    View {
		      effect: if on { Grayscale(amount: gray) } else { none }
		      width: 120; height: 40; background: #ff0000
		      shadow: Shadow(color: #0000ff, radius: 2, y: 6)
		      View {
		        width: 120; height: 20; background: #00ff00
		        on press { taps += 1 }
		      }
		    }
		    View {
		      effect: if on { Wave(amplitude: 6, animated: true) } else { none }
		      width: 121; height: 40; background: #0000ff
		    }
		    View {
		      effect: if on { Cells(cell: 20) } else { none }
		      width: 122; height: 40
		      Row {
		        View { width: 15; height: 40; background: #ff0000 }
		        View { width: 107; height: 40; background: #00ff00 }
		      }
		    }
		    Button("Color") { on press { gray = 0 } }
		    Button("Off") { on press { on = false } }
		  }
		}
		app { E() }
	`)
	fx := func(tr *Tree, w float64) map[string]any { return vobj(viewSized(t, tr, w, 40), "effect") }
	tr := a.Until(func(tr *Tree) bool {
		for _, w := range []float64{120, 121, 122} {
			n := viewSized(t, tr, w, 40)
			if n.Get("effect") == nil || vnum(vobj(n, "effect"), "drawn") == 0 {
				return false
			}
		}
		return true
	})
	scale := vnum(tr.Environment, "scale")
	for _, w := range []float64{120, 121, 122} {
		e := fx(tr, w)
		if !vbool(e, "pipeline") || vbool(e, "failed") || !vbool(e, "above") || !vbool(e, "hidden") || vnum(e, "layerLane") < 0 {
			t.Fatalf("the %v-wide view's effect: %v", w, e)
		}
		if p, d := vnums(e, "pixels"), vnums(e, "drawableSize"); len(p) != 2 || p[0] != w*scale || p[1] != 40*scale || d[0] != p[0] || d[1] != p[1] {
			t.Errorf("the %v-wide view's content %v and drawable %v, at scale %v", w, p, d, scale)
		}
	}
	if s := vnum(fx(tr, 120), "shadow"); s != 1 {
		t.Errorf("the output casts no shadow: %v", s)
	}
	if !vbool(fx(tr, 121), "animated") || !vbool(visualState(tr), "shaderClock") {
		t.Errorf("no clock for the animated effect: %v", fx(tr, 121))
	}

	gray := viewSized(t, tr, 120, 40)
	cells := viewSized(t, tr, 122, 40)
	isGray := func(r, g, b uint32, want uint32) bool {
		return absDiff(r, want) < 14 && absDiff(g, want) < 14 && absDiff(b, want) < 14
	}
	// Green on top, red under it: in gray, the right way up (green's gray
	// is lighter).
	if r, g, b := snapPixel(t, a, tr, gray, 60, 10); !isGray(r, g, b, 150) {
		t.Errorf("the gray view's top shows %d,%d,%d, not green's gray", r, g, b)
	}
	if r, g, b := snapPixel(t, a, tr, gray, 60, 30); !isGray(r, g, b, 76) {
		t.Errorf("the gray view's bottom shows %d,%d,%d, not red's gray", r, g, b)
	}
	// The cells: the first one's center is red, so the green beside it in
	// the content is red.
	if r, g, b := snapPixel(t, a, tr, cells, 17, 10); r < 200 || g > 60 || b > 60 {
		t.Errorf("the first cell shows %d,%d,%d at 17, not its center's red", r, g, b)
	}

	// The animated one draws on; the gray one only as something changes.
	drawn, drawnGray := vnum(fx(tr, 121), "drawn"), vnum(fx(tr, 120), "drawn")
	tr = a.Until(func(tr *Tree) bool { return vnum(fx(tr, 121), "drawn") > drawn+5 })

	// The view under the effect still takes clicks.
	child := tr.FindText("log:0")
	if child == nil {
		t.Fatalf("no log:\n%s", tr.Raw())
	}
	var press *Node
	for _, n := range tr.Kind("View") {
		if len(n.Frame) == 4 && n.Frame[2] == 120 && n.Frame[3] == 20 {
			press = n
		}
	}
	if press == nil {
		t.Fatalf("no pressable view:\n%s", tr.Raw())
	}
	a.Do(fmt.Sprintf("mouse down %s 10 10,up %s 10 10", vid(press), vid(press)))
	tr = a.Until(func(tr *Tree) bool { return vlogOf(tr) == "1" })

	// Its uniforms: drawn again, its colors back.
	a.Do("tap Color")
	tr = a.Until(func(tr *Tree) bool { return vnum(fx(tr, 120), "drawn") > drawnGray })
	if r, g, b := snapPixel(t, a, tr, viewSized(t, tr, 120, 40), 60, 10); r > 60 || g < 200 || b > 60 {
		t.Errorf("at amount 0 the gray view's top shows %d,%d,%d, not green", r, g, b)
	}

	// None: the content shows itself again, and the clock stops.
	a.Do("tap Off")
	tr = a.Until(func(tr *Tree) bool {
		return viewSized(t, tr, 120, 40).Get("effect") == nil && viewSized(t, tr, 121, 40).Get("effect") == nil &&
			viewSized(t, tr, 122, 40).Get("effect") == nil && !vbool(visualState(tr), "shaderClock")
	})
	if r, g, b := snapPixel(t, a, tr, viewSized(t, tr, 120, 40), 60, 30); r < 200 || g > 60 || b > 60 {
		t.Errorf("without its effect the view's bottom shows %d,%d,%d, not red", r, g, b)
	}
	if r, g, b := snapPixel(t, a, tr, viewSized(t, tr, 122, 40), 17, 10); r > 60 || g < 200 || b > 60 {
		t.Errorf("without its effect the cells' view shows %d,%d,%d at 17, not green", r, g, b)
	}
}

func absDiff(a, b uint32) uint32 {
	if a > b {
		return a - b
	}
	return b - a
}
