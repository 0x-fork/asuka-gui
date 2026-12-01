package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The CLI's own tests run asuka test on fresh packages: none of them
// keeps or reuses results, but the cache's own tests.
func TestMain(m *testing.M) {
	os.Setenv("ASUKA_TEST_CACHE", "0")
	os.Exit(m.Run())
}

// A test whose code and inputs passed before isn't run again; changing
// what one test reaches runs that one only; --no-cache runs them all.
func TestKeptResults(t *testing.T) {
	t.Setenv("ASUKA_TEST_CACHE", t.TempDir())
	dir := writePkg(t, map[string]string{
		"asuka.toml": "name = \"kept\"\n",
		"lib.asuka": `var two = 2

fn double(x: int) -> int = x * 2
fn triple(x: int) -> int = x * 3

test "double" {
  expect(double(two) == 4)
}

test "triple" {
  print("tripling")
  expect(triple(two) == 6)
}
`,
	})
	run := func(args ...string) string {
		t.Helper()
		out, err := asukaTest(t, append(args, dir)...)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	if out := run(); strings.Contains(out, "cached") {
		t.Fatalf("a first run kept results:\n%s", out)
	}
	out := run()
	if !strings.Contains(out, "ok   double (cached)") || !strings.Contains(out, "ok   triple (cached)") || !strings.Contains(out, "tripling") || !strings.Contains(out, "(2 cached)") {
		t.Fatalf("a second run:\n%s", out)
	}
	src, _ := os.ReadFile(dir + "/lib.asuka")
	changed := strings.NewReplacer("x * 3", "x * 2 * 2", "triple(two) == 6", "triple(two) == 8").Replace(string(src))
	os.WriteFile(dir+"/lib.asuka", []byte(changed), 0o644)
	out = run()
	if !strings.Contains(out, "ok   double (cached)") || !strings.Contains(out, "ok   triple\n") {
		t.Fatalf("after changing triple:\n%s", out)
	}
	if out := run("--no-cache"); strings.Contains(out, "cached") {
		t.Fatalf("--no-cache:\n%s", out)
	}
}

// A kept result is kept with what its test read that isn't code: a file
// or an environment variable that changed runs it again; one that read
// what can't be read again (another program) isn't kept.
func TestKeptResultsInputs(t *testing.T) {
	t.Setenv("ASUKA_TEST_CACHE", t.TempDir())
	t.Setenv("ASUKA_KEPT_GREETING", "hi")
	dir := writePkg(t, map[string]string{
		"asuka.toml": "name = \"inputs\"\n",
		"data.txt":   "one\n",
		"lib.asuka": `import platform/fs
import platform/os
import platform/command

test "reads a file" {
  let text = try fs.readText("data.txt")
  expect(text.count() > 0)
}

test "reads the environment" {
  expect(os.env("ASUKA_KEPT_GREETING") != none)
}

test "runs a program" {
  let out = try await command.run("echo", args: ["hi"])
  expect(out.stdout.string().trim() == "hi")
}

test "reads nothing" {
  expect(1 + 1 == 2)
}
`,
	})
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	run := func() string {
		t.Helper()
		out, err := asukaTest(t, ".")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	cached := func(out, name string) bool { return strings.Contains(out, "ok   "+name+" (cached)") }
	run()
	out := run()
	if !cached(out, "reads a file") || !cached(out, "reads the environment") || !cached(out, "reads nothing") || cached(out, "runs a program") {
		t.Fatalf("a second run:\n%s", out)
	}
	os.WriteFile("data.txt", []byte("two lines\nnow\n"), 0o644)
	out = run()
	if cached(out, "reads a file") || !cached(out, "reads the environment") || !cached(out, "reads nothing") {
		t.Fatalf("after changing the file:\n%s", out)
	}
	t.Setenv("ASUKA_KEPT_GREETING", "hello")
	out = run()
	if !cached(out, "reads a file") || cached(out, "reads the environment") || !cached(out, "reads nothing") {
		t.Fatalf("after changing the variable:\n%s", out)
	}
}

// A directory's listing, an archive and a database file are inputs too;
// a database in memory isn't one.
func TestKeptResultsMoreInputs(t *testing.T) {
	t.Setenv("ASUKA_TEST_CACHE", t.TempDir())
	dir := writePkg(t, map[string]string{
		"asuka.toml": "name = \"inputs\"\n",
		"docs/a.txt": "a\n",
		"lib.asuka": `import platform/fs
import platform/sqlite

test "lists a directory" {
  expect(try fs.readDir("docs").count() > 0)
}

test "reads an archive" {
  expect(try fs.listArchive("data.zip").count() > 0)
}

struct Count {
  n: int
}

test "reads a database" {
  let db = try sqlite.open("DBPATH")
  let rows: [Count] = try await db.query("select count(*) as n from notes where id > ?", [0])
  expect(rows.count() == 1)
  db.close()
}

test "a database in memory" {
  let db = try sqlite.open(":memory:")
  let rows: [Count] = try await db.query("select ? as n", [1])
  expect(rows.count() == 1)
  db.close()
}
`,
	})
	lib, _ := os.ReadFile(filepath.Join(dir, "lib.asuka"))
	os.WriteFile(filepath.Join(dir, "lib.asuka"), []byte(strings.Replace(string(lib), "DBPATH", filepath.Join(dir, "data.db"), 1)), 0o644)
	writeZip(t, filepath.Join(dir, "data.zip"), "one.txt", "1")
	writeZip(t, filepath.Join(dir, "other.zip"), "two.txt", "2")
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	// The database the test reads: made with the test's own platform/sqlite.
	setup := writePkg(t, map[string]string{
		"asuka.toml": "name = \"setup\"\n",
		"setup.asuka": `import platform/sqlite

test "makes it" {
  let db = try sqlite.open("` + filepath.Join(dir, "data.db") + `")
  try db.migrate(["create table if not exists notes (id integer primary key)"])
  try await db.exec("insert into notes default values", [0])
  db.close()
}
`,
	})
	if out, err := asukaTest(t, "--no-cache", setup); err != nil {
		t.Fatalf("setup: %v\n%s", err, out)
	}
	run := func() string {
		t.Helper()
		out, err := asukaTest(t, ".")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	cached := func(out, name string) bool { return strings.Contains(out, "ok   "+name+" (cached)") }
	run()
	out := run()
	for _, name := range []string{"lists a directory", "reads an archive", "reads a database", "a database in memory"} {
		if !cached(out, name) {
			t.Fatalf("%s isn't kept:\n%s", name, out)
		}
	}
	os.WriteFile(filepath.Join("docs", "b.txt"), []byte("b\n"), 0o644)
	out = run()
	if cached(out, "lists a directory") || !cached(out, "reads an archive") || !cached(out, "reads a database") {
		t.Fatalf("after adding a file to the directory:\n%s", out)
	}
	os.Rename("other.zip", "data.zip")
	out = run()
	if !cached(out, "lists a directory") || cached(out, "reads an archive") || !cached(out, "a database in memory") {
		t.Fatalf("after replacing the archive:\n%s", out)
	}
	if out, err := asukaTest(t, "--no-cache", setup); err != nil { // a second row
		t.Fatalf("setup again: %v\n%s", err, out)
	}
	out = run()
	if cached(out, "reads a database") || !cached(out, "a database in memory") {
		t.Fatalf("after changing the database:\n%s", out)
	}
}

func writeZip(t *testing.T, path, name, text string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, err := z.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(text))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}
