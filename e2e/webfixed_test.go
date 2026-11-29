//go:build e2e

package e2e

import (
	"encoding/json"
	"math"
	"testing"
)

// A switch, a checkbox, a spinner and progress rings are drawn at their
// own size whatever their frame (the web host says so as it measures
// them: asuka_measure_max), so stretched across a 300-point column or
// grown in a row each one's view is that size, centered where it was given
// more (e2e/testdata/webfixed).
func TestFixedControlsWeb(t *testing.T) {
	browser := chrome()
	if browser == "" {
		t.Skip("no Chrome (ASUKA_CHROME)")
	}
	url := webServer(t, "e2e/testdata/webfixed")
	d := devtoolsPage(t, browser, url, "1")
	// The spinner turns: the page never settles, but its layout is done
	// once the text below the controls shows.
	waitText(t, d, "ready")
	var raw string
	js := `JSON.stringify([...document.querySelectorAll(".asuka-toggle-box, .asuka-activity, .asuka-ring")].map(e => {
		const r = e.getBoundingClientRect(), p = e.parentElement.getBoundingClientRect();
		return {cls: e.className, x: r.x - p.x, w: r.width, h: r.height, pw: p.width};
	}))`
	if err := pageEval(d, js, &raw); err != nil {
		t.Fatal(err)
	}
	var got []struct {
		Cls     string
		X, W, H float64
		PW      float64
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 6 {
		t.Fatalf("%d controls, want 6: %s", len(got), raw)
	}
	// Each in its parent: the column's 300; the row's last 200, after the text.
	want := []struct {
		left, width float64
		w, h        float64 // 0: its own, less than half the room
	}{
		{0, 300, 0, 0}, // the switch
		{0, 300, 0, 0}, // the checkbox
		{0, 300, 20, 20},
		{0, 300, 32, 32},
		{0, 300, 60, 60},
		{100, 200, 0, 0}, // the grown switch
	}
	for i, g := range got {
		w := want[i]
		if w.w > 0 && (math.Abs(g.W-w.w) > 0.5 || math.Abs(g.H-w.h) > 0.5) {
			t.Errorf("%s %d: %gx%g, want %gx%g", g.Cls, i, g.W, g.H, w.w, w.h)
		}
		if g.W <= 0 || g.W >= w.width/2 {
			t.Errorf("%s %d: %g wide: not its own size in %g", g.Cls, i, g.W, w.width)
		}
		if mid := g.X + g.W/2; math.Abs(mid-(w.left+w.width/2)) > 1 {
			t.Errorf("%s %d: at %g, %g wide: not centered in %g from %g", g.Cls, i, g.X, g.W, w.width, w.left)
		}
	}
}
