package compile

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/asuka/internal/pkgs"
	"github.com/egoist/asuka/lang/check"
	"github.com/egoist/asuka/lang/syntax"
	"github.com/egoist/asuka/std"
)

// Pure packages and platform packages (rfcs/0019). A package is a
// platform package when it calls platform code: it declares some (a
// platform interface or component, a platform fn that isn't pure, an
// extern declaration, C of its own in asuka.toml's [c]) or it imports a
// package that does. Every other package is pure: it computes, defines
// types and builds UI. What's said is reported, not enforced: a pure
// package runs on every target, and a platform package where its code
// does.
//
// The standard library's packages (std/…, which the CLI carries) are the
// language's own: their views are elements every target's host draws,
// their platform fns what the core implements for every target. They're
// pure unless they import a platform package, which TestStdPure keeps
// from happening.

// A Class is what a package is: pure, or a platform package and why.
type Class struct {
	Platform bool
	// Reason is what makes it one: "declares platform interface Battery
	// (battery.asuka:12)", "has C of its own (asuka.toml's [c])",
	// "imports platform/http (app.asuka:3)". "" for a pure package.
	Reason string
	// Via is the imports from it to the package that declares platform
	// code, that one last (none: it declares it itself).
	Via []string
}

// String says the class in a line: "pure", or "a platform package:
// imports platform/http (app.asuka:3), which declares platform fn get".
func (c Class) String() string {
	if !c.Platform {
		return "pure"
	}
	return "a platform package: " + c.Reason
}

// Classify says what each package of prog is (the prelude left out).
func Classify(prog *check.Program, fset *syntax.FileSet) map[*check.Package]Class {
	out := map[*check.Package]Class{}
	var visit func(p *check.Package, seen map[*check.Package]bool) Class
	visit = func(p *check.Package, seen map[*check.Package]bool) Class {
		if c, ok := out[p]; ok {
			return c
		}
		if seen[p] {
			return Class{} // a cycle, which the checker reports
		}
		seen[p] = true
		c := own(p, fset)
		if !c.Platform {
			// The first import (in source order) of a platform package.
			for _, f := range p.Files {
				if isTestFile(f, fset) {
					continue
				}
				for _, im := range f.Imports {
					dep := importedPackage(p, im)
					if dep == nil || dep.Prelude {
						continue
					}
					dc := visit(dep, seen)
					if dc.Platform {
						c = Class{Platform: true, Reason: fmt.Sprintf("imports %s (%s)", dep.Path, where(fset, im.Range().Start)), Via: append([]string{dep.Path}, dc.Via...)}
						c.Reason += ", which " + dc.Reason
						break
					}
				}
				if c.Platform {
					break
				}
			}
		}
		out[p] = c
		return c
	}
	for _, p := range prog.Packages {
		if p != nil && !p.Prelude {
			visit(p, map[*check.Package]bool{})
		}
	}
	return out
}

// own is what p declares itself.
func own(p *check.Package, fset *syntax.FileSet) Class {
	if strings.HasPrefix(p.Path, std.Prefix) {
		return Class{}
	}
	for _, f := range p.Files {
		if isTestFile(f, fset) {
			continue
		}
		for _, d := range f.Decls {
			if r := platformDecl(d, fset); r != "" {
				return Class{Platform: true, Reason: "declares " + r}
			}
		}
	}
	if p.Dir != "" {
		if c, err := pkgs.ReadC(p.Dir); err == nil && !c.Empty() {
			return Class{Platform: true, Reason: "has C of its own (asuka.toml's [c])"}
		}
	}
	return Class{}
}

// platformDecl says the platform code d declares, with where ("platform
// fn now (clock.asuka:42)"), or "".
func platformDecl(d syntax.Node, fset *syntax.FileSet) string {
	at := func(n syntax.Node) string { return where(fset, n.Range().Start) }
	switch d := d.(type) {
	case *syntax.InterfaceDecl:
		if d.Native.IsValid() {
			return fmt.Sprintf("platform interface %s (%s)", d.Name.Name, at(d))
		}
	case *syntax.ComponentDecl:
		if d.Native.IsValid() {
			return fmt.Sprintf("platform component %s (%s)", d.Name.Name, at(d))
		}
	case *syntax.FuncDecl:
		if d.Extern.IsValid() {
			return fmt.Sprintf("extern fn %s (%s)", d.Name.Name, at(d))
		}
		if d.Native.IsValid() && !d.Pure.IsValid() {
			return fmt.Sprintf("platform fn %s (%s)", d.Name.Name, at(d))
		}
	case *syntax.StructDecl:
		if d.Extern.IsValid() {
			return fmt.Sprintf("extern struct %s (%s)", d.Name.Name, at(d))
		}
		for _, m := range d.Members {
			if r := platformDecl(m, fset); r != "" {
				return r
			}
		}
	case *syntax.EnumDecl:
		for _, m := range d.Members {
			if r := platformDecl(m, fset); r != "" {
				return r
			}
		}
	case *syntax.ExternTypeDecl:
		return fmt.Sprintf("extern type %s (%s)", d.Name.Name, at(d))
	}
	return ""
}

// importedPackage is the package im names among p's imports.
func importedPackage(p *check.Package, im *syntax.ImportDecl) *check.Package {
	want := importPathOf(im)
	for _, dep := range p.Imports {
		if dep == nil {
			continue
		}
		if dep.Path == want || (im.Relative && filepath.Base(dep.Dir) == filepath.Base(want)) {
			return dep
		}
	}
	return nil
}

// importPathOf is the path im says: std/json, ./util, ../model.
func importPathOf(im *syntax.ImportDecl) string {
	var segs []string
	for _, s := range im.Path {
		segs = append(segs, s.Name)
	}
	path := strings.Join(segs, "/")
	if im.Relative {
		if im.Up > 0 {
			return strings.Repeat("../", im.Up) + path
		}
		return "./" + path
	}
	return path
}

func isTestFile(f *syntax.SourceFile, fset *syntax.FileSet) bool {
	return f.File != nil && strings.HasSuffix(f.File.Name(), "_test.asuka")
}

// where is pos as file:line, the file's base name.
func where(fset *syntax.FileSet, pos syntax.Pos) string {
	if fset == nil || !pos.IsValid() {
		return "?"
	}
	p := fset.Position(pos)
	return fmt.Sprintf("%s:%d", filepath.Base(p.Filename), p.Line)
}
