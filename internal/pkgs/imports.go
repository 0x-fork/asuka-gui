package pkgs

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// A Graph is a build's packages, read from the project's asuka.toml and
// each dependency's: every package once, by its name (rfcs/0019).
type Graph struct {
	// Dirs are the packages' directories, by name.
	Dirs map[string]string
	// Local are the path dependencies' directories (asuka dev watches
	// them as it does the project's own), sorted.
	Local []string
	// deps are what each package may import (its asuka.toml's
	// [dependencies]): "" the project's.
	deps map[string]map[string]bool
}

type chosen struct {
	dep  Dep
	dir  string
	by   string // who names it: "the app", or a package's name
	root bool
}

// LoadGraph reads the dependencies of the project in dir, fetching what
// isn't in the cache. One package by a name is in a build: when two
// packages name it at different versions, it's an error naming both,
// unless the project names it too, which settles it for every package.
func LoadGraph(dir string) (*Graph, error) {
	m, err := ReadManifest(dir)
	if err != nil {
		return nil, err
	}
	g := &Graph{Dirs: map[string]string{}, deps: map[string]map[string]bool{"": {}}}
	if len(m.Dependencies) == 0 {
		return g, nil
	}
	picked := map[string]*chosen{}
	var queue []string
	for _, key := range sortedKeys(m.Dependencies) {
		d, err := ParseDep(key, m.Dependencies[key])
		if err != nil {
			return nil, fmt.Errorf("%s: %v", ManifestFile, err)
		}
		g.deps[""][key] = true
		c := &chosen{dep: d, by: "the app", root: true}
		if c.dir, err = Fetch(d, dir); err != nil {
			return nil, err
		}
		if err := checkName(c); err != nil {
			return nil, err
		}
		picked[key] = c
		queue = append(queue, key)
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		c := picked[name]
		pm, err := ReadManifest(c.dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		g.deps[name] = map[string]bool{}
		for _, key := range sortedKeys(pm.Dependencies) {
			d, err := ParseDep(key, pm.Dependencies[key])
			if err != nil {
				return nil, fmt.Errorf("%s's %s: %v", name, ManifestFile, err)
			}
			g.deps[name][key] = true
			if d.Path != "" && c.dep.Path == "" {
				return nil, fmt.Errorf("%s names %s by a directory (%s): a published package's dependencies are repositories at versions", name, key, d.Path)
			}
			if have, ok := picked[key]; ok {
				if have.root || same(have, d, c.dir) {
					continue
				}
				return nil, fmt.Errorf("%s is named at two versions: %s by %s, %s by %s; name it in %s to choose one for every package", key, have.dep.Where(), have.by, d.Where(), name, ManifestFile)
			}
			nc := &chosen{dep: d, by: name}
			if nc.dir, err = Fetch(d, c.dir); err != nil {
				return nil, fmt.Errorf("%s (named by %s): %v", key, name, err)
			}
			if err := checkName(nc); err != nil {
				return nil, err
			}
			picked[key] = nc
			queue = append(queue, key)
		}
	}
	for name, c := range picked {
		g.Dirs[name] = c.dir
		if c.dep.Path != "" {
			g.Local = append(g.Local, c.dir)
		}
	}
	sort.Strings(g.Local)
	return g, nil
}

// same reports whether d names the package c is: the same files.
func same(c *chosen, d Dep, from string) bool {
	if d.Path != "" || c.dep.Path != "" {
		if d.Path == "" || c.dep.Path == "" {
			return false
		}
		p := d.Path
		if !filepath.IsAbs(p) {
			p = filepath.Join(from, filepath.FromSlash(p))
		}
		return filepath.Clean(p) == filepath.Clean(c.dir)
	}
	return d.Hash == c.dep.Hash
}

// checkName fails when a package's own name isn't the one it's named by.
func checkName(c *chosen) error {
	m, err := ReadManifest(c.dir)
	if err != nil {
		return err
	}
	if m.Name != "" && m.Name != c.dep.Key {
		return fmt.Errorf("%s: %s is named %s: a dependency's line is under its name (%s = \"…\")", c.dep.Key, c.dep.Where(), m.Name, m.Name)
	}
	return nil
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Imports resolves what a project's packages import, for the compiler:
// the first dependency asked for loads the graph (LoadGraph), so a
// project without dependencies never reads the network.
type Imports struct {
	dir  string
	once sync.Once
	g    *Graph
	err  error
}

// NewImports resolves the imports of the project in dir.
func NewImports(dir string) *Imports { return &Imports{dir: dir} }

// Resolve finds the package that from (a dependency's name; "" for the
// project) imports as path: its name and its directory.
func (im *Imports) Resolve(from, path string) (id, dir string, err error) {
	im.once.Do(func() { im.g, im.err = LoadGraph(im.dir) })
	if im.err != nil {
		return "", "", im.err
	}
	if !im.g.deps[from][path] {
		if from == "" {
			hint := ""
			if !strings.Contains(path, "/") {
				hint = ": add it with asuka add <its repository>"
			}
			return "", "", fmt.Errorf("no dependency %s%s", path, hint)
		}
		return "", "", fmt.Errorf("%s has no dependency %s", from, path)
	}
	d, ok := im.g.Dirs[path]
	if !ok {
		return "", "", fmt.Errorf("no package %s", path)
	}
	return path, d, nil
}
