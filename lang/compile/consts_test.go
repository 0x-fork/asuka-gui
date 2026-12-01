package compile

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/asuka/lang/ir"
)

// Values made at build time (rfcs/0018): what's pure is made by the
// runner and read back; what isn't (the clock, a file's var, a file) is
// made as the program starts; a throw is constant-throws.

const constsProgram = `import std/regex
import platform/clock
import platform/fs

struct Point {
  x: int
  y: int
}

enum Shape {
  circle(r: float)
  dot
}

let squares = (1..5).map(x => x * x)
let table = ["a": Point(x: 1, y: 2)]
let names = table.keys().map(k => k.upper())
let shapes: [Shape] = [Shape.circle(r: 1.5), .dot].map(s => s)
let pair = (squares.count(), "five")
let word = regex.must("[a-z]+")
let maybe: Point? = if squares.count() > 9 { Point(x: 0, y: 0) } else { none }

var counter = 0

fn next() -> int {
  counter += 1
  return counter
}

let first = next()
let started = clock.now()
let text = try? fs.readText("/nonexistent/asuka")

fn main() {
  print(squares, names, shapes, pair.1, word.matches("abc"), maybe, first, counter, next(), text, started.unix() > 0)
}
`

func TestBuildTimeValues(t *testing.T) {
	runner := testRunner(t)
	bt := &BuildTime{Runner: func() (string, error) { return runner, nil }}
	files := map[string][]byte{"main.asuka": []byte(constsProgram)}
	checked := Files(files, &Options{CheckOnly: true})
	if err := checked.Err(); err != nil {
		t.Fatal(err)
	}
	values, errs := buildTimeValues(checked.Program, bt, &ir.Options{})
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	var made []string
	for g := range values {
		// The program's own (its packages' are made too: std/archive's
		// defaultLimit, which platform/fs imports).
		if g.Pkg == checked.Program.Root {
			made = append(made, g.Name())
		}
	}
	slices.Sort(made)
	if want := []string{"maybe", "names", "pair", "shapes", "squares", "word"}; !slices.Equal(made, want) {
		t.Errorf("made at build time: %v, want %v", made, want)
	}

	res := Files(files, &Options{BuildTime: bt})
	if err := res.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.Module.Builtins, "const.load") {
		t.Error("the program doesn't read its values back (const.load)")
	}
	// What it prints is what it would without them: the same values, and
	// the var the impure let wrote written once, as it started.
	want := `[1, 4, 9, 16, 25] ["A"] [.circle(r: 1.5), .dot] five true none 1 1 2 none true`
	for _, backend := range []string{"VM", "C"} {
		var r MainRun
		var err error
		if backend == "VM" {
			r, err = RunMain(runner, res.Module, MainOptions{})
		} else {
			r, err = RunMainC(res.Module, true, MainOptions{})
		}
		if err != nil {
			t.Fatalf("%s: %v\n%s%s", backend, err, r.Stdout, r.Stderr)
		}
		if got := strings.TrimSpace(r.Stdout); got != want {
			t.Errorf("%s: %s, want %s", backend, got, want)
		}
	}
}

func TestBuildTimeThrows(t *testing.T) {
	runner := testRunner(t)
	bt := &BuildTime{Runner: func() (string, error) { return runner, nil }}
	src := "import std/regex\n\nlet ok = regex.must(\"[a-z]+\")\nlet word = regex.must(\"[a-z\")\nlet after = word.pattern + \"!\"\n\nfn main() {\n  print(ok.pattern, after)\n}\n"
	res := Files(map[string][]byte{"main.asuka": []byte(src)}, &Options{BuildTime: bt, CheckOnly: true})
	var codes []string
	for _, d := range res.Diags {
		codes = append(codes, d.Code+" "+d.Msg)
	}
	if len(res.Diags) != 1 || res.Diags[0].Code != "constant-throws" || res.Diags[0].Pos.Line != 4 || !strings.Contains(res.Diags[0].Msg, "word is made at build time") {
		t.Fatalf("diagnostics: %q", codes)
	}
}

// A let that can't be made (no runner) is made as the program starts,
// said once.
func TestBuildTimeWithoutRunner(t *testing.T) {
	var notes []string
	bt := &BuildTime{Runner: func() (string, error) { return "", errNoCC }, Note: func(s string) { notes = append(notes, s) }}
	src := "let squares = (1..3).map(x => x * x)\n\nfn main() {\n  print(squares)\n}\n"
	for range 2 {
		res := Files(map[string][]byte{"main.asuka": []byte(src)}, &Options{BuildTime: bt})
		if err := res.Err(); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(res.Module.Builtins, "const.load") {
			t.Error("a value read back that nothing made")
		}
	}
	if len(notes) != 1 {
		t.Errorf("notes: %q, want one", notes)
	}
}

var errNoCC = errors.New("no C compiler")
