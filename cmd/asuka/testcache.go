package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/asuka/internal/appbuild"
	"github.com/egoist/asuka/internal/cachedir"
	"github.com/egoist/asuka/lang/bytecode"
)

// Test results kept (rfcs/0018): asuka test runs a test only when what
// it runs changed since it last passed. A test's key is a hash of the
// code it can reach (its function, and the functions, closures, shapes,
// methods and constants those reach; the module's init, its app and its
// data, which every test sees), what it reads of the project (its stored
// snapshots), and how it's run (the runner, the platform, the property
// tests' seed and cases). A test whose key passed before is reported as
// passing, with what it printed and the diagnostics it saw then.

// testCache keeps passed tests' results, a file per key.
type testCache struct {
	dir string
}

// openTestCache is the cache of passed tests: ASUKA_TEST_CACHE's
// directory when it's set (0: none), else the build cache's tests.
func openTestCache() *testCache {
	switch d := os.Getenv("ASUKA_TEST_CACHE"); d {
	case "0", "off":
		return nil
	case "":
		return &testCache{dir: cachedir.Path("tests")}
	default:
		return &testCache{dir: d}
	}
}

// cachedResult is what a passed test left: what it printed, and saw,
// and what it read that isn't code, each with what it was then.
type cachedResult struct {
	Output []string           `json:"output,omitempty"`
	Diags  []appbuild.RunDiag `json:"diags,omitempty"`
	Inputs []cachedInput      `json:"inputs,omitempty"`
}

// cachedInput is a file or an environment variable a test read, and its
// fingerprint as it read it (inputPrint).
type cachedInput struct {
	appbuild.TestInput
	Print string `json:"print"`
}

// keepable reports whether r's result may be kept: it read nothing that
// can't be read again (the network, a process).
func keepable(r appbuild.TestResult) bool {
	for _, in := range r.Inputs {
		if in.Kind == "opaque" {
			return false
		}
	}
	return true
}

// inputsOf are r's inputs with their fingerprints now.
func inputsOf(r appbuild.TestResult) []cachedInput {
	out := make([]cachedInput, 0, len(r.Inputs))
	for _, in := range r.Inputs {
		out = append(out, cachedInput{in, inputPrint(in)})
	}
	return out
}

// current reports whether what a kept result read is still what it was.
func (r *cachedResult) current() bool {
	for _, in := range r.Inputs {
		if inputPrint(in.TestInput) != in.Print {
			return false
		}
	}
	return true
}

// inputPrint is what an input is now: a file's bytes' hash, a
// directory's names and kinds, absent; an environment variable's value,
// or that it's unset; the environment's every variable.
func inputPrint(in appbuild.TestInput) string {
	h := sha256.New()
	switch in.Kind {
	case "db":
		// Its writes are in its write-ahead log until a checkpoint.
		return inputPrint(appbuild.TestInput{Kind: "file", Name: in.Name}) + " " + inputPrint(appbuild.TestInput{Kind: "file", Name: in.Name + "-wal"})
	case "file":
		st, err := os.Stat(in.Name)
		if err != nil {
			return "absent"
		}
		if st.IsDir() {
			es, err := os.ReadDir(in.Name)
			if err != nil {
				return "unreadable"
			}
			for _, e := range es {
				fmt.Fprintf(h, "%s %v\x00", e.Name(), e.IsDir())
			}
			return "dir " + hex.EncodeToString(h.Sum(nil))
		}
		f, err := os.Open(in.Name)
		if err != nil {
			return "unreadable"
		}
		defer f.Close()
		if _, err := io.Copy(h, f); err != nil {
			return "unreadable"
		}
		return fmt.Sprintf("file %o %s", st.Mode().Perm(), hex.EncodeToString(h.Sum(nil)))
	case "env":
		if v, ok := os.LookupEnv(in.Name); ok {
			fmt.Fprint(h, v)
			return "set " + hex.EncodeToString(h.Sum(nil))
		}
		return "unset"
	case "environ":
		env := os.Environ()
		sort.Strings(env)
		for _, e := range env {
			fmt.Fprintf(h, "%s\x00", e)
		}
		return hex.EncodeToString(h.Sum(nil))
	}
	return "?" // what can't be read again never matches
}

func (c *testCache) path(key string) string { return filepath.Join(c.dir, key[:2], key+".json") }

// get is key's result, when one passed.
func (c *testCache) get(key string) (*cachedResult, bool) {
	b, err := os.ReadFile(c.path(key))
	if err != nil {
		return nil, false
	}
	var r cachedResult
	if json.Unmarshal(b, &r) != nil || !r.current() {
		return nil, false
	}
	now := time.Now()
	os.Chtimes(c.path(key), now, now) // used: kept the longest
	return &r, true
}

// put keeps a passed test's result under key.
func (c *testCache) put(key string, r cachedResult) {
	b, err := json.Marshal(r)
	if err != nil {
		return
	}
	p := c.path(key)
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return
	}
	tmp := fmt.Sprintf("%s.%d.tmp", p, os.Getpid())
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, p)
	}
}

// keysOfTests is each test's key, by name. common is what every test's key
// says of how they run.
func keysOfTests(m *bytecode.Module, common string, snaps *snapshots) map[string]string {
	h := moduleHasher{m: m, funcs: map[uint32][]byte{}, shapes: map[uint32][]byte{}}
	h.methods = map[string][]uint32{}
	for _, s := range m.Shapes {
		for name, f := range s.Methods {
			h.methods[name] = append(h.methods[name], f)
		}
	}
	shared := []uint32{m.Init}
	if m.App >= 0 {
		shared = append(shared, uint32(m.App))
	}
	out := map[string]string{}
	for _, t := range m.Tests {
		k := sha256.New()
		fmt.Fprintf(k, "asuka test 1\x00%s\x00%s\x00", common, t.Name)
		for _, p := range t.Params {
			fmt.Fprintf(k, "%s:%s\x00", p.Name, p.Desc)
		}
		k.Write([]byte(m.Data))
		for _, g := range m.Globals {
			k.Write([]byte{byte(g)})
		}
		for _, l := range h.reach(append([]uint32{t.Func}, shared...)) {
			k.Write(l)
		}
		// Its stored snapshots, which it compares with.
		var keys []string
		for sk := range snaps.values {
			if test, _ := snapKey(sk); test == t.Name {
				keys = append(keys, sk)
			}
		}
		sort.Strings(keys)
		for _, sk := range keys {
			fmt.Fprintf(k, "snap %q %q\x00", sk, snaps.values[sk])
		}
		out[t.Name] = hex.EncodeToString(k.Sum(nil))
	}
	return out
}

// A moduleHasher hashes what code reaches in a module: each function by
// its own code, with the constants, builtins, shapes and functions it
// names written as what they are, not their indexes, which shift as
// other code changes.
type moduleHasher struct {
	m       *bytecode.Module
	funcs   map[uint32][]byte // each function's own hash
	shapes  map[uint32][]byte
	methods map[string][]uint32 // the functions CALLI may reach by a name
}

// reach is the hashes of what roots reach, sorted: functions, and the
// shapes they make or test (and their methods, which interface calls and
// the runtime's hooks reach).
func (h *moduleHasher) reach(roots []uint32) [][]byte {
	seenF := map[uint32]bool{}
	seenS := map[uint32]bool{}
	var out [][]byte
	work := append([]uint32(nil), roots...)
	var shapeWork []uint32
	for len(work) > 0 || len(shapeWork) > 0 {
		if len(shapeWork) > 0 {
			s := shapeWork[len(shapeWork)-1]
			shapeWork = shapeWork[:len(shapeWork)-1]
			if seenS[s] || int(s) >= len(h.m.Shapes) {
				continue
			}
			seenS[s] = true
			sd := h.m.Shapes[s]
			out = append(out, h.shape(s))
			for _, f := range sd.Methods {
				work = append(work, f)
			}
			for _, f := range sd.Fields {
				if f.Shape >= 0 {
					shapeWork = append(shapeWork, uint32(f.Shape))
				}
			}
			for _, c := range sd.Cases {
				for _, f := range c.Fields {
					if f.Shape >= 0 {
						shapeWork = append(shapeWork, uint32(f.Shape))
					}
				}
			}
			continue
		}
		f := work[len(work)-1]
		work = work[:len(work)-1]
		if seenF[f] || int(f) >= len(h.m.Funcs) {
			continue
		}
		seenF[f] = true
		fh, refs, shapes, methods := h.function(f)
		out = append(out, fh)
		work = append(work, refs...)
		shapeWork = append(shapeWork, shapes...)
		for _, name := range methods {
			work = append(work, h.methods[name]...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return string(out[i]) < string(out[j]) })
	return out
}

// function is f's own hash, and the functions, shapes and method names
// its code names.
func (h *moduleHasher) function(i uint32) (sum []byte, funcs, shapes []uint32, methods []string) {
	f := &h.m.Funcs[i]
	k := sha256.New()
	fmt.Fprintf(k, "func %s %s %d %d %d %v %v\x00", f.Name, f.File, f.NParams, f.Ret, f.Flags, f.Kinds, f.CapKinds)
	for _, hd := range f.Handlers {
		fmt.Fprintf(k, "handler %d %d %d %v\x00", hd.Start, hd.End, hd.Target, hd.Rethrows)
	}
	for _, in := range f.Inlines {
		if int(in.Func) < len(h.m.Funcs) {
			fmt.Fprintf(k, "inline %s %s\x00", h.m.Funcs[in.Func].Name, h.m.Funcs[in.Func].File)
		}
	}
	code := f.Code
	for pc := 0; pc < len(code); {
		op := bytecode.Op(code[pc])
		if int(op) >= len(bytecode.Ops) {
			// Not an instruction this compiler writes: its words as they are.
			word(k, uint64(code[pc]))
			pc++
			continue
		}
		word(k, uint64(op))
		at := pc + 1
		name := bytecode.Ops[op].Name
		for _, o := range bytecode.Ops[op].Operands {
			if o.Words() == 2 {
				v := bytecode.Word32(code, at)
				at += 2
				switch o {
				case bytecode.Func:
					funcs = append(funcs, v)
					if int(v) < len(h.m.Funcs) {
						fmt.Fprintf(k, "f:%s:%s\x00", h.m.Funcs[v].Name, h.m.Funcs[v].File)
					}
				case bytecode.Shape:
					if v != math.MaxUint32 {
						shapes = append(shapes, v)
						if int(v) < len(h.m.Shapes) {
							fmt.Fprintf(k, "s:%s\x00", h.m.Shapes[v].Name)
						}
					} else {
						word(k, uint64(v))
					}
				case bytecode.Const:
					switch {
					case (name == "KINT" || name == "DIVIK" || name == "MODIK") && int(v) < len(h.m.Ints):
						fmt.Fprintf(k, "i:%d\x00", h.m.Ints[v])
					case name == "KFLOAT" && int(v) < len(h.m.Floats):
						fmt.Fprintf(k, "d:%x\x00", math.Float64bits(h.m.Floats[v]))
					case int(v) < len(h.m.Strings):
						fmt.Fprintf(k, "t:%q\x00", h.m.Strings[v])
						if name == "CALLI" {
							methods = append(methods, h.m.Strings[v])
						}
					default:
						word(k, uint64(v))
					}
				default:
					word(k, uint64(v))
				}
				continue
			}
			v := code[at]
			at++
			if o == bytecode.Built && int(v) < len(h.m.Builtins) {
				fmt.Fprintf(k, "b:%s\x00", h.m.Builtins[v])
				continue
			}
			word(k, uint64(v))
		}
		pc += op.Width()
	}
	return k.Sum(nil), funcs, shapes, methods
}

// shape is a shape's hash: its name, fields, cases and methods' names.
func (h *moduleHasher) shape(i uint32) []byte {
	if s, ok := h.shapes[i]; ok {
		return s
	}
	sd := h.m.Shapes[i]
	k := sha256.New()
	fmt.Fprintf(k, "shape %s %v\x00", sd.Name, sd.IsError)
	field := func(f bytecode.Field) {
		sn := ""
		if f.Shape >= 0 && int(f.Shape) < len(h.m.Shapes) {
			sn = h.m.Shapes[f.Shape].Name
		}
		fmt.Fprintf(k, "field %q %d %s\x00", f.Name, f.Kind, sn)
	}
	for _, f := range sd.Fields {
		field(f)
	}
	for _, c := range sd.Cases {
		fmt.Fprintf(k, "case %s\x00", c.Name)
		for _, f := range c.Fields {
			field(f)
		}
	}
	names := make([]string, 0, len(sd.Methods))
	for n := range sd.Methods {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(k, "method %s\x00", n)
	}
	sum := k.Sum(nil)
	h.shapes[i] = sum
	return sum
}

func word(h hash.Hash, v uint64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	h.Write(b[:])
}

// fileHash is the hash of the file at path's bytes ("" when it can't be
// read).
func fileHash(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// runnerIdentity is what tells one build of the runner from another: a
// cached result is the runner's that ran it.
func runnerIdentity() string {
	exe, err := os.Executable()
	if err != nil {
		return "?"
	}
	st, err := os.Stat(exe)
	if err != nil {
		return exe
	}
	return fmt.Sprintf("%s %d %d", exe, st.Size(), st.ModTime().UnixNano())
}

// cacheable reports whether tr's run may use and keep results: not when
// it measures (benches, coverage, fuzzing) or changes the project
// (--update), nor with --no-cache.
func (tr *testRun) cacheable() bool {
	return !tr.noCache && !tr.bench && !tr.fuzz && !tr.cover && !tr.update
}

func testCommon(tr *testRun) string {
	return strings.Join([]string{runnerIdentity(), testPlatform(tr.platform), fmt.Sprint(tr.seed), fmt.Sprint(tr.cases), fmt.Sprint(tr.ci)}, "\x00")
}
