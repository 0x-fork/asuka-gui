package compile

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/asuka/lang/ir"
)

// Values made at build time are the values the program would make as it
// starts: random data types (ints of every width, floats with their
// edges, strings past ASCII, bytes, chars, bools, durations, optionals,
// arrays, sets, maps, tuples, structs, enums with payloads, nested), a
// let each computed through a function, printed by a program compiled
// with build-time values and by one without, on the VM and compiled to C.
func TestBuildTimeValuesRoundTrip(t *testing.T) {
	runner := testRunner(t)
	for seed := int64(1); seed <= 6; seed++ {
		seed := seed
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			src := randomConstsProgram(rand.New(rand.NewSource(seed)), 40)
			files := map[string][]byte{"main.asuka": []byte(src)}
			plain := Files(files, nil)
			if err := plain.Err(); err != nil {
				t.Fatalf("%v\n%s", err, src)
			}
			bt := &BuildTime{Runner: func() (string, error) { return runner, nil }}
			// Every let is made at build time: data, made by a pure call.
			values, errs := buildTimeValues(plain.Program, bt, &ir.Options{})
			if len(errs) > 0 || len(values) != 40 {
				t.Fatalf("%d of 40 made at build time (%v)\n%s", len(values), errs, src)
			}
			made := Files(files, &Options{BuildTime: bt})
			if err := made.Err(); err != nil {
				t.Fatalf("%v\n%s", err, src)
			}
			if !slices.Contains(made.Module.Builtins, "const.load") {
				t.Fatalf("nothing was made at build time:\n%s", src)
			}
			for _, backend := range []string{"VM", "C"} {
				run := func(r *Result) string {
					var out MainRun
					var err error
					if backend == "VM" {
						out, err = RunMain(runner, r.Module, MainOptions{})
					} else {
						out, err = RunMainC(r.Module, true, MainOptions{})
					}
					if err != nil {
						t.Fatalf("%s: %v\n%s%s", backend, err, out.Stdout, out.Stderr)
					}
					return out.Stdout
				}
				if got, want := run(made), run(plain); got != want {
					t.Errorf("%s: made at build time:\n%s\nas the program starts:\n%s\nprogram:\n%s", backend, got, want, src)
				}
			}
		})
	}
}

// randomConstsProgram is n lets of random data types and values, each
// made by a function (so not a literal init makes directly), and a main
// that prints them.
func randomConstsProgram(r *rand.Rand, n int) string {
	var b strings.Builder
	b.WriteString(`struct Point {
  x: int
  label: string?
  tags: [string]
}

enum Shape {
  dot
  circle(r: float, at: Point)
  path([Point])
}

enum Level {
  low
  high
}

fn id<T>(x: T) -> T = x

`)
	var names []string
	for i := 0; i < n; i++ {
		typ, val := randomValue(r, 3)
		name := fmt.Sprintf("v%d", i)
		fmt.Fprintf(&b, "let %s: %s = id(%s)\n", name, typ, val)
		names = append(names, name)
	}
	b.WriteString("\nfn main() {\n")
	for _, name := range names {
		fmt.Fprintf(&b, "  print(%s)\n", name)
	}
	b.WriteString("}\n")
	return b.String()
}

// randomValue is a random type, as Asuka writes it, and a value of it.
func randomValue(r *rand.Rand, depth int) (string, string) {
	scalar := func() (string, string) {
		switch r.Intn(13) {
		case 0:
			return "int", fmt.Sprint([]int64{0, -1, 9223372036854775807, -9223372036854775807, r.Int63n(1000) - 500}[r.Intn(5)])
		case 1:
			return "u8", fmt.Sprint(r.Intn(256))
		case 2:
			return "i16", fmt.Sprint(r.Intn(65536) - 32768)
		case 3:
			return "u64", []string{"0", "18446744073709551615", "9223372036854775808"}[r.Intn(3)]
		case 4:
			return "float", []string{"0.1", "-0.0", "1e308", "5e-324", "3.141592653589793", "(0.0 / 0.0)", "(1.0 / 0.0)", "(-1.0 / 0.0)"}[r.Intn(8)]
		case 5:
			return "bool", []string{"true", "false"}[r.Intn(2)]
		case 6:
			return "string", []string{`""`, `"héllo, 世界 🌏"`, `"tab\tnew\nline \"q\" \\ \{x}"`, `"a"`}[r.Intn(4)]
		case 7:
			return "char", []string{`'a'`, `'\n'`, `'\u{1F600}'`, `'é'`}[r.Intn(4)]
		case 8:
			return "bytes", []string{"bytes()", "bytes([0, 255, 7, 128])"}[r.Intn(2)]
		case 9:
			return "Duration", []string{"300ms", "2s", "1h", "0ms"}[r.Intn(4)]
		case 10:
			return "Level", []string{".low", ".high"}[r.Intn(2)]
		case 11:
			return "Point", []string{`Point(x: 1, label: none, tags: [])`, `Point(x: -3, label: "p", tags: ["a", "b"])`}[r.Intn(2)]
		default:
			return "Shape", []string{".dot", `.circle(r: 1.5, at: Point(x: 2, label: "c", tags: ["t"]))`, `.path([Point(x: 0, label: none, tags: []), Point(x: 9, label: "q", tags: ["z"])])`}[r.Intn(3)]
		}
	}
	if depth == 0 {
		return scalar()
	}
	switch r.Intn(7) {
	case 0:
		t, v := randomValue(r, depth-1)
		if strings.HasSuffix(t, "?") {
			return t, v
		}
		if r.Intn(2) == 0 {
			return t + "?", "none"
		}
		return t + "?", v
	case 1:
		t, v := randomValue(r, depth-1)
		var vs []string
		for i := r.Intn(4); i > 0; i-- {
			_, w := randomOf(r, t, v, depth-1)
			vs = append(vs, w)
		}
		return "[" + t + "]", "[" + strings.Join(vs, ", ") + "]"
	case 2:
		kt, kv := []string{"string", "int"}[r.Intn(2)], ""
		vt, vv := randomValue(r, depth-1)
		var es []string
		for i := r.Intn(4); i > 0; i-- {
			if kt == "string" {
				kv = fmt.Sprintf(`"k%d"`, i)
			} else {
				kv = fmt.Sprint(i * 7)
			}
			_, w := randomOf(r, vt, vv, depth-1)
			es = append(es, kv+": "+w)
		}
		if len(es) == 0 {
			return "[" + kt + ": " + vt + "]", "[:]"
		}
		return "[" + kt + ": " + vt + "]", "[" + strings.Join(es, ", ") + "]"
	case 3:
		at, av := randomValue(r, depth-1)
		bt, bv := randomValue(r, depth-1)
		return "(" + at + ", " + bt + ")", "(" + av + ", " + bv + ")"
	case 4:
		return "Set<int>", "Set([3, 1, 2, 1])"
	default:
		return scalar()
	}
}

// randomOf is another value of t, when one can be made; else v again.
func randomOf(r *rand.Rand, t, v string, depth int) (string, string) {
	for i := 0; i < 20; i++ {
		u, w := randomValue(r, depth)
		if u == t {
			return u, w
		}
	}
	return t, v
}
