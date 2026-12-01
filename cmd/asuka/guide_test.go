package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/asuka/internal/guide"
	"github.com/egoist/asuka/lang/diag"
)

// asuka guide's pages, embedded in the CLI, are what the docs and the
// diagnostics' table make now: go generate ./cmd/asuka writes them.
func TestGuideCurrent(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, lang := range diag.Languages {
		want, err := guide.Build(root, lang)
		if err != nil {
			t.Fatal(err)
		}
		got, err := guides.ReadFile("guide/" + lang + ".md")
		if err != nil || string(got) != want {
			t.Errorf("cmd/asuka/guide/%s.md isn't current: go generate ./cmd/asuka", lang)
		}
	}
	en, _ := guides.ReadFile("guide/en.md")
	for _, part := range []string{"## Workflow", "asuka check --json", "### A tour of Asuka", "### Components", "### Tests", "## Diagnostic codes", "- write-in-binding: state written where the UI follows it."} {
		if !strings.Contains(string(en), part) {
			t.Errorf("the guide has no %q", part)
		}
	}
	if strings.Contains(string(en), "```asuka check") || strings.Contains(string(en), "](../") {
		t.Error("the guide has the docs' own markup: checked fences, relative links")
	}
}

// asuka new and asuka pkg new write AGENTS.md beside the project's
// files, for an app, a program and a package; never into a directory
// that has files.
func TestNewAgentsMD(t *testing.T) {
	for _, args := range [][]string{{}, {"--bin"}, {"pkg"}} {
		dir := filepath.Join(t.TempDir(), "proj")
		make := cmdNew
		if len(args) > 0 && args[0] == "pkg" {
			make, args = cmdPkgNew, nil
		}
		if err := make(append(args, dir)); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.Contains(string(b), "`asuka guide`") || !strings.Contains(string(b), "asuka explain <code>") {
			t.Errorf("%v: AGENTS.md:\n%s", args, b)
		}
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("mine"), 0o644)
	if err := cmdNew([]string{dir}); err == nil {
		t.Error("asuka new in a directory with files")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md")); string(b) != "mine" {
		t.Errorf("a project's own AGENTS.md: %s", b)
	}
}

// asuka platform generate makes a platform package's targets' projects
// the first time, each with a stub of what it declares, and the glue;
// then only the glue, never the package's own files again.
func TestPlatformGenerateProjects(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "haptics")
	if err := cmdPkgNew([]string{dir}); err != nil {
		t.Fatal(err)
	}
	src := `/// Buzzes the device.
pub platform interface Buzzer {
  fn buzz(times: int) -> bool
  async fn ready() throws -> string
}

/// A level meter.
pub platform component Meter {
  prop level: float = 0
}
`
	if err := os.WriteFile(filepath.Join(dir, "haptics.asuka"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdPlatform([]string{"generate", dir}); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{
		"Package.swift":             "HapticsNative",
		"swift/Haptics.swift":       "final class SwiftBuzzer: Buzzer",
		"swift/Haptics.asuka.swift": "public protocol Buzzer",
		"android/build.gradle.kts":  "com.android.library",
		"web/haptics.js":            "export function makeMeter(events)",
		"desktop/haptics.c":         "haptics_make_Buzzer",
	} {
		b, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || !strings.Contains(string(b), want) {
			t.Errorf("%s: %v, want %q in:\n%s", file, err, want, b)
		}
	}
	// The stub is the package's: generating again leaves it.
	stub := filepath.Join(dir, "swift", "Haptics.swift")
	os.WriteFile(stub, []byte("// mine\n"), 0o644)
	if err := cmdPlatform([]string{"generate", dir}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(stub); string(b) != "// mine\n" {
		t.Errorf("the stub was written over: %s", b)
	}
	if err := cmdPlatform([]string{"generate", "--check", dir}); err != nil {
		t.Errorf("--check after generate: %v", err)
	}
}

// asuka platform add makes a target's project for a package that has
// others, and leaves the ones it has.
func TestPlatformAdd(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "haptics")
	if err := cmdPkgNew([]string{dir}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "haptics.asuka"), []byte("/// Buzzes the device.\npub platform interface Buzzer {\n  fn buzz(times: int) -> bool\n}\n"), 0o644)
	if err := cmdPlatform([]string{"generate", "--projects", "swift", dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "android")); err == nil {
		t.Fatal("--projects swift made android's")
	}
	stub := filepath.Join(dir, "swift", "Haptics.swift")
	os.WriteFile(stub, []byte("// mine\n"), 0o644)
	// A package with a project: a plain generate makes no other.
	if err := cmdPlatform([]string{"generate", dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "android")); err == nil {
		t.Fatal("generate made a project for a package that has one")
	}
	// android by its target's name, swift's left as it is.
	if err := cmdPlatform([]string{"add", "android", "ios", dir}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "android", "build.gradle.kts")); err != nil || !strings.Contains(string(b), "com.android.library") {
		t.Errorf("android's project: %v %s", err, b)
	}
	if b, _ := os.ReadFile(stub); string(b) != "// mine\n" {
		t.Errorf("swift's stub was written over: %s", b)
	}
	if err := cmdPlatform([]string{"generate", "--check", dir}); err != nil {
		t.Errorf("--check after add: %v", err)
	}
	if err := cmdPlatform([]string{"add", "tizen", dir}); err == nil || !strings.Contains(err.Error(), "no target \"tizen\"") {
		t.Errorf("an unknown target: %v", err)
	}
}
