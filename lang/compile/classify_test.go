package compile

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/asuka/std"
)

// std is pure (rfcs/0019): no std package imports a platform package,
// and what it declares of platform code is the language's own.
func TestStdPure(t *testing.T) {
	ps, err := std.Packages()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for path, dir := range ps {
		if !strings.HasPrefix(path, std.Prefix) {
			continue
		}
		n++
		res, err := Dir(dir, &Options{CheckOnly: true})
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		classes := Classify(res.Program, res.Fset)
		if c := classes[res.Program.Root]; c.Platform {
			t.Errorf("%s is %s", path, c)
		}
	}
	if n < 20 {
		t.Fatalf("%d std packages", n)
	}
}

// What makes a package a platform package, and what's said of it.
func TestClassify(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
	}{
		{"pure", "import std/json\n\nfn f() -> string = json.encode([1])\n", "pure"},
		{"clock", "import platform/clock\n\nfn f() -> Duration = clock.monotonic()\n", "a platform package: imports platform/clock (main.asuka:1), which declares platform fn monotonic (clock.asuka:"},
		{"own", "pub platform interface Battery {\n  fn level() -> float\n}\n", "a platform package: declares platform interface Battery (main.asuka:1)"},
		{"extern", "extern fn abs(x: int32) -> int32\n", "a platform package: declares extern fn abs (main.asuka:1)"},
		{"pure platform fn", "pure platform fn twice(x: int) -> int\n", "pure"},
	} {
		res := Files(map[string][]byte{"main.asuka": []byte(c.src)}, &Options{CheckOnly: true})
		got := Classify(res.Program, res.Fset)[res.Program.Root].String()
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// A platform package's own class: platform/http declares its
	// interfaces; std/json is pure.
	ps, _ := std.Packages()
	res, err := Dir(ps["platform/http"], &Options{CheckOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if c := Classify(res.Program, res.Fset)[res.Program.Root]; !c.Platform || filepath.Base(ps["platform/http"]) != "http" {
		t.Errorf("platform/http: %s", c)
	}
}
