// Package symbolscan finds the symbol names (SF Symbols' names, which
// every host draws with a glyph of its own) that the docs, the examples,
// the template and the std and platform packages use, so a host's test can
// check each one is in its table: a name outside it shows nothing.
package symbolscan

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/egoist/asuka/lang/prelude"
	"github.com/egoist/asuka/lang/syntax"
)

var (
	nameRe  = regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9]+)*$`)
	fenceRe = regexp.MustCompile("(?ms)^```asuka[^\n]*\n(.*?)^```")
	// fragmentRe finds symbol names in a docs fragment the parser can't
	// read whole: Symbol("name"), icon: "name", symbol: "name".
	fragmentRe = regexp.MustCompile(`(?:\bSymbol\(|\b(?:icon|symbol):\s*)"([^"]+)"`)
)

// Dirs are the directories under the repository's root that Used reads.
var Dirs = []string{"docs", "examples", "std", "sdk", "template"}

// Used is every symbol name the .asuka files and the docs' asuka fences
// under root's Dirs use, each with the files (relative to root, with
// slashes, sorted) that use it.
func Used(root string) (map[string][]string, error) {
	used := map[string][]string{}
	add := func(name, where string) {
		if !nameRe.MatchString(name) || IsFileName(name) {
			return
		}
		used[name] = append(used[name], where)
	}
	for _, dir := range Dirs {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() {
				switch e.Name() {
				case "node_modules", "dist", "build", ".gradle":
					return filepath.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			switch filepath.Ext(path) {
			case ".asuka":
				src, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				f, _ := syntax.ParseFile(syntax.NewFileSet(), path, src)
				Names(f, func(n string) { add(n, rel) })
			case ".md":
				src, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				for _, m := range fenceRe.FindAllStringSubmatch(string(src), -1) {
					f, errs := syntax.ParseFile(syntax.NewFileSet(), path, []byte(m[1]))
					Names(f, func(n string) { add(n, rel) })
					if len(errs) > 0 {
						for _, s := range fragmentRe.FindAllStringSubmatch(m[1], -1) {
							add(s[1], rel)
						}
					}
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for _, where := range used {
		sort.Strings(where)
	}
	return used, nil
}

// IsFileName tells an image's or a file's name ("logo.png"), which an
// icon can be too, from a symbol's.
func IsFileName(name string) bool {
	switch filepath.Ext(name) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".pdf", ".json", ".heic", ".ico", ".icns":
		return true
	}
	return false
}

// isString tells a function's result type is string.
func isString(t syntax.Type) bool {
	n, ok := t.(*syntax.NamedType)
	return ok && len(n.Path) == 1 && n.Path[0].Name == "string"
}

// Names calls f with the string literals of file's expressions that name
// a symbol: a Symbol's name, an element's icon or symbol key (as an
// argument, positional or labeled, or set in its block), any call's icon:
// or symbol: argument, and the strings a function named icon or symbol
// returns.
func Names(file *syntax.SourceFile, f func(string)) {
	if file == nil {
		return
	}
	strs := func(n syntax.Node) {
		if n == nil {
			return
		}
		syntax.Inspect(n, func(n syntax.Node) bool {
			if s, ok := n.(*syntax.StringLit); ok && len(s.Interps) == 0 && len(s.Segments) == 1 {
				f(s.Segments[0])
			}
			return true
		})
	}
	isSymbolKey := func(name string) bool { return name == "icon" || name == "symbol" }
	syntax.Inspect(file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CallExpr:
			if n.Args == nil {
				return true
			}
			name := ""
			switch fn := n.Fun.(type) {
			case *syntax.Ident:
				name = fn.Name
			case *syntax.MemberExpr:
				name = fn.Name.Name
			}
			var positional []string // the element's positional keys, in order
			if el := prelude.FindElement(name); el != nil {
				for _, k := range el.Keys {
					if k.Positional {
						positional = append(positional, k.Name)
					}
				}
			}
			pos := 0
			for _, a := range n.Args.List {
				if a.Label != nil {
					if isSymbolKey(a.Label.Name) {
						strs(a.Value)
					}
					continue
				}
				if pos < len(positional) && (isSymbolKey(positional[pos]) || name == "Symbol" && positional[pos] == "name") {
					strs(a.Value)
				}
				pos++
			}
		case *syntax.PropSet:
			if isSymbolKey(n.Name.Name) {
				strs(n.Value)
			}
		case *syntax.FuncDecl:
			if n.Name == nil || !isSymbolKey(n.Name.Name) || !isString(n.Result) {
				return true
			}
			if n.Value != nil {
				strs(n.Value)
			}
			if n.Body != nil {
				syntax.Inspect(n.Body, func(n syntax.Node) bool {
					if r, ok := n.(*syntax.ReturnStmt); ok && r.Value != nil {
						strs(r.Value)
					}
					return true
				})
			}
		}
		return true
	})
}
