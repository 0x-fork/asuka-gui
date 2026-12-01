package pkgs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/egoist/asuka/internal/toml"
)

// ManifestFile is a project's and a package's manifest.
const ManifestFile = "asuka.toml"

// Manifest is what the package manager reads of asuka.toml (the CLI
// reads the rest).
type Manifest struct {
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	Description  string            `json:"description"`
	License      string            `json:"license"`
	Repository   string            `json:"repository"`
	Dependencies map[string]string `json:"dependencies"`
	// Bin are the project's programs ([bin.<name>]): command-line tools
	// in directories of their own, the table's key the executable's name.
	Bin map[string]BinTarget `json:"bin"`
}

// BinTarget is a program of a project's: [bin.<name>] path = "cli", or
// one another toolchain builds: build = ["go", "build", "-o", "{out}", "."].
type BinTarget struct {
	// Path is its package's directory, relative to the project's.
	Path string `json:"path"`
	// Build is the command that builds it, run in the project's directory,
	// with placeholders for the target ({out}, {os}, {arch}, {target}...:
	// appbuild.BuildVars) in its arguments, Env's values and Output.
	Build []string `json:"build"`
	// Env is what Build runs with over the CLI's environment.
	Env map[string]string `json:"env"`
	// Output is where Build leaves the program, relative to the project,
	// when it can't write it to {out} (cargo's target/<triple>/release).
	Output string `json:"output"`
}

// ReadManifest reads dir's asuka.toml (an empty manifest when there's
// none).
func ReadManifest(dir string) (*Manifest, error) {
	m := &Manifest{}
	b, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if err := toml.Unmarshal(b, m); err != nil {
		return nil, fmt.Errorf("%s:%v", ManifestFile, err)
	}
	return m, nil
}

// CheckName says why a package's or a dependency's name can't be one: a
// name is a word, as it's imported (import charts): a letter, then
// letters, digits and _. std/ and platform/ are the standard library's
// and the platform SDK's, which only the CLI carries.
func CheckName(name string) error {
	for _, p := range []string{"std/", "platform/", "asuka/"} {
		if strings.HasPrefix(name, p) {
			return fmt.Errorf("%s: %s is the standard library's and the platform SDK's namespace (std/<name>, platform/<name>), not a package's", name, p)
		}
	}
	if !packageName.MatchString(name) {
		return fmt.Errorf("%q: a package's name is a word, as it's imported (charts, ui_kit): a letter, then letters, digits and _", name)
	}
	return nil
}

var packageName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

var tableHeader = regexp.MustCompile(`^\s*\[`)

// SetDependency writes key = spec in the [dependencies] table of dir's
// asuka.toml, keeping the rest of the file as it is (its comments and
// order); spec "" removes the dependency.
func SetDependency(dir, key, spec string) error {
	p := filepath.Join(dir, ManifestFile)
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	out := setDependency(b, key, spec)
	if err := toml.Unmarshal(out, &Manifest{}); err != nil {
		return fmt.Errorf("editing %s: %v", ManifestFile, err)
	}
	return os.WriteFile(p, out, 0o644)
}

func quoteKey(k string) string {
	if regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(k) {
		return k
	}
	return strconv.Quote(k)
}

func setDependency(b []byte, key, spec string) []byte {
	lines := strings.Split(string(b), "\n")
	start, end := -1, len(lines)
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "[dependencies]" {
			start = i
			continue
		}
		if start >= 0 && i > start && tableHeader.MatchString(l) {
			end = i
			break
		}
	}
	line := quoteKey(key) + " = " + strconv.Quote(spec)
	if start < 0 {
		if spec == "" {
			return b
		}
		s := strings.TrimRight(string(b), "\n")
		if s != "" {
			s += "\n\n"
		}
		return []byte(s + "[dependencies]\n" + line + "\n")
	}
	// The table's entries: replace or remove the key's, else add it,
	// keeping them sorted when they were.
	for i := start + 1; i < end; i++ {
		t := strings.TrimSpace(lines[i])
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		k, _, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if uq, err := strconv.Unquote(k); err == nil {
			k = uq
		}
		if k == key {
			if spec == "" {
				lines = append(lines[:i], lines[i+1:]...)
			} else {
				lines[i] = line
			}
			return []byte(strings.Join(lines, "\n"))
		}
	}
	if spec == "" {
		return b
	}
	// After the table's last entry.
	at := end
	for at > start+1 && strings.TrimSpace(lines[at-1]) == "" {
		at--
	}
	lines = append(lines[:at], append([]string{line}, lines[at:]...)...)
	return []byte(strings.Join(lines, "\n"))
}
