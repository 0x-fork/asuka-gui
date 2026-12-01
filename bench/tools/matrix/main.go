// Command matrix measures asuka's commands as Roc measures its own
// (rtfeldman.com/roc-0.1.0): asuka check and asuka test on the
// repository's apps, each in four states, as the median of runs of the
// whole command (instructions retired, which a loaded machine doesn't
// move, and wall time), printed as a Markdown table (bench/tools/README.md).
//
//	go run ./bench/tools/matrix -cli ./asuka -runs 5
//
// The states:
//
//   - cold: nothing cached (a fresh ASUKA_CACHE: the runner and its core
//     built again, nothing made at build time or kept of the tests);
//   - warm: run once before, nothing changed;
//   - root: a function added to the app's root file before each run;
//   - import: a function added to a package the root imports (its own
//     package, beside it) before each run.
//
// Each app is copied to a temporary directory first: nothing in the
// repository changes.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// An app is what's measured: its directory, its root file, and a file of
// a package it imports ("": none).
type app struct {
	dir, root, imported string
}

var apps = []app{
	{"examples/counter", "app.asuka", ""},
	{"examples/notes", "app.asuka", "model/model.asuka"},
	{"examples/hackernews", "app.asuka", ""},
	{"examples/usage", "app.asuka", ""},
}

func main() {
	cli := flag.String("cli", "asuka", "the asuka CLI to measure")
	runs := flag.Int("runs", 5, "runs per measurement (the median is reported)")
	only := flag.String("apps", "", "a comma-separated subset of the apps (examples/notes,...)")
	flag.Parse()
	exe, err := filepath.Abs(*cli)
	if err != nil {
		fail(err)
	}
	if _, err := os.Stat(exe); err != nil {
		if p, err := exec.LookPath(*cli); err == nil {
			exe = p
		} else {
			fail(fmt.Errorf("no CLI at %s", *cli))
		}
	}
	root, err := repoRoot()
	if err != nil {
		fail(err)
	}
	fmt.Printf("| app | command | cold | warm | root changed | import changed |\n|---|---|---:|---:|---:|---:|\n")
	for _, a := range apps {
		if *only != "" && !strings.Contains(","+*only+",", ","+a.dir+",") {
			continue
		}
		for _, cmd := range []string{"check", "test"} {
			cells := []string{a.dir, "asuka " + cmd}
			for _, state := range []string{"cold", "warm", "root", "import"} {
				if state == "import" && a.imported == "" {
					cells = append(cells, "—")
					continue
				}
				m, err := measure(exe, root, a, cmd, state, *runs)
				if err != nil {
					fail(fmt.Errorf("%s %s %s: %v", a.dir, cmd, state, err))
				}
				cells = append(cells, m)
			}
			fmt.Println("| " + strings.Join(cells, " | ") + " |")
		}
	}
}

// measure runs cmd on a copy of a in state, runs times: the median of
// its instructions and its wall time.
func measure(exe, root string, a app, cmd, state string, runs int) (string, error) {
	var instrs []float64
	var walls []time.Duration
	for i := 0; i < runs; i++ {
		work, err := os.MkdirTemp("", "asuka-matrix")
		if err != nil {
			return "", err
		}
		dir := filepath.Join(work, filepath.Base(a.dir))
		if err := copyDir(filepath.Join(root, a.dir), dir); err != nil {
			return "", err
		}
		cache := filepath.Join(work, "cache")
		env := []string{"ASUKA_TEST_CACHE=" + filepath.Join(work, "tests")}
		if state == "cold" {
			env = append(env, "ASUKA_CACHE="+cache)
		} else {
			// Run once first: what a warm build finds.
			if _, _, err := run(exe, dir, cmd, env); err != nil {
				return "", err
			}
		}
		switch state {
		case "root":
			err = addFunc(filepath.Join(dir, a.root), i)
		case "import":
			err = addFunc(filepath.Join(dir, a.imported), i)
		}
		if err != nil {
			return "", err
		}
		n, wall, err := run(exe, dir, cmd, env)
		os.RemoveAll(work)
		if err != nil {
			return "", err
		}
		instrs = append(instrs, n)
		walls = append(walls, wall)
	}
	sort.Float64s(instrs)
	sort.Slice(walls, func(i, j int) bool { return walls[i] < walls[j] })
	med := len(instrs) / 2
	in := ""
	if instrs[med] > 0 {
		in = fmt.Sprintf("%.0fM, ", instrs[med]/1e6)
	}
	return in + fmtDuration(walls[med]), nil
}

var retired = regexp.MustCompile(`(\d+)\s+instructions retired`)

// run runs asuka cmd in dir: the instructions it retired (macOS's
// /usr/bin/time -l; 0 elsewhere) and its wall time.
func run(exe, dir, cmd string, env []string) (float64, time.Duration, error) {
	args := []string{exe, cmd, "."}
	name := args[0]
	if runtime.GOOS == "darwin" {
		name, args = "/usr/bin/time", append([]string{"-l"}, args...)
	} else {
		args = args[1:]
	}
	c := exec.Command(name, args...)
	c.Dir = dir
	c.Env = append(os.Environ(), env...)
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	start := time.Now()
	err := c.Run()
	wall := time.Since(start)
	if err != nil {
		return 0, 0, fmt.Errorf("%v\n%s", err, out.String())
	}
	var n float64
	if m := retired.FindStringSubmatch(out.String()); m != nil {
		n, _ = strconv.ParseFloat(m[1], 64)
	}
	return n, wall, nil
}

// addFunc adds a function to the file at path, a different one each run.
func addFunc(path string, i int) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	b = append(b, fmt.Sprintf("\nfn benchmarkEdit%d(x: int) -> int = x + %d\n", i, i)...)
	return os.WriteFile(path, b, 0o644)
}

func copyDir(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if d.IsDir() && (d.Name() == "dist" || d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) && rel != "." {
			return filepath.SkipDir
		}
		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

func repoRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for d := wd; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "core", "runner", "main.c")); err == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("run it in the repository")
		}
	}
}

func fmtDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%.0f ms", float64(d)/float64(time.Millisecond))
	}
	return fmt.Sprintf("%.2f s", d.Seconds())
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "matrix:", err)
	os.Exit(1)
}
