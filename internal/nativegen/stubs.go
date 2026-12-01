package nativegen

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Stub is the implementation a project starts with, for the package's
// platform declarations (asuka platform generate, the first time a
// project is made): each interface's make function and a class whose
// methods say they aren't implemented on the project's targets yet, and
// each view's make function and a plain view with its props' setters.
// Its path is relative to the package's directory; it's the package's
// to change, never generated again.
func Stub(p *Package, project string) (path string, src []byte) {
	switch project {
	case "swift":
		return filepath.Join(SwiftDir, upperCamel(p.Name)+".swift"), stubSwift(p)
	case "android":
		dir := append([]string{"android", "src", "main", "kotlin"}, strings.Split(KotlinPackage(p.Path), ".")...)
		return filepath.Join(append(dir, upperCamel(p.Name)+".kt")...), stubKotlin(p)
	case "web":
		return filepath.Join("web", JSImpl(p)), stubJS(p)
	case "desktop":
		return filepath.Join(DesktopDir, p.Name+".c"), stubC(p)
	}
	return "", nil
}

func stubSwift(p *Package) []byte {
	g := &swiftGen{p: p, helpers: map[string]*Type{}, enums: map[string]*EnumDecl{}, structs: map[string]*StructDecl{}, ifaces: map[string]*Interface{}, class: SwiftClass(p.Path)}
	for _, e := range p.Enums {
		g.enums[e.Name] = e
	}
	for _, s := range p.Structs {
		g.structs[s.Name] = s
	}
	for _, it := range p.Interfaces {
		g.ifaces[it.Name] = it
	}
	var b strings.Builder
	fmt.Fprintf(&b, "// The %s package's Swift: what it declares, implemented on iOS and\n// macOS (%s, beside it, is what asuka platform generate writes).\nimport Asuka\nimport Foundation\n", p.Name, SwiftFile(p))
	for _, it := range p.Interfaces {
		main := ""
		if it.MainThread {
			main = "@MainActor "
		}
		fmt.Fprintf(&b, "\n%sfinal class Swift%s: %s {\n", main, it.Name, it.Name)
		for _, m := range it.Methods {
			mm := ""
			if m.MainThread && !it.MainThread {
				mm = "@MainActor "
			}
			fmt.Fprintf(&b, "    %sfunc %s {\n        fatalError(\"%s.%s isn't implemented on iOS and macOS yet\")\n    }\n", mm, g.signature(m), it.Name, lowerCamel(m.Name))
		}
		fmt.Fprintf(&b, "}\n\n%sfunc make%s() throws -> any %s { Swift%s() }\n", main, it.Name, it.Name, it.Name)
	}
	for _, v := range p.Views {
		fmt.Fprintf(&b, "\n@MainActor final class Swift%s: %s {\n    let view = AsukaPlatformView()\n", v.Name, v.Name)
		for _, f := range v.Props {
			fmt.Fprintf(&b, "    func set%s(_ value: %s) {}\n", f.Name, g.typ(f.Type))
		}
		fmt.Fprintf(&b, "}\n\n@MainActor func make%s(_ events: %sEvents) -> any %s { Swift%s() }\n", v.Name, v.Name, v.Name, v.Name)
	}
	return []byte(b.String())
}

func stubKotlin(p *Package) []byte {
	g := &kotlinGen{p: p, helpers: map[string]*Type{}, enums: map[string]*EnumDecl{}, structs: map[string]*StructDecl{}, ifaces: map[string]*Interface{}}
	for _, e := range p.Enums {
		g.enums[e.Name] = e
	}
	for _, s := range p.Structs {
		g.structs[s.Name] = s
	}
	for _, it := range p.Interfaces {
		g.ifaces[it.Name] = it
	}
	var b strings.Builder
	fmt.Fprintf(&b, "// The %s package's Kotlin: what it declares, implemented on Android\n// (%s, beside it, is what asuka platform generate writes).\npackage %s\n", p.Name, filepath.Base(KotlinFile(p)), KotlinPackage(p.Path))
	for _, it := range p.Interfaces {
		fmt.Fprintf(&b, "\nprivate class Kotlin%s : %s {\n", it.Name, it.Name)
		for _, m := range it.Methods {
			fmt.Fprintf(&b, "    override %s = TODO(\"%s.%s isn't implemented on Android yet\")\n", g.signature(m), it.Name, lowerCamel(m.Name))
		}
		fmt.Fprintf(&b, "}\n\nfun make%s(): %s = Kotlin%s()\n", it.Name, it.Name, it.Name)
	}
	for _, v := range p.Views {
		fmt.Fprintf(&b, "\nprivate class Kotlin%s(events: %sEvents) : %s {\n    override val view: android.view.View = android.view.View(events.context)\n", v.Name, v.Name, v.Name)
		for _, f := range v.Props {
			fmt.Fprintf(&b, "    override fun set%s(value: %s) {}\n", f.Name, g.typ(f.Type))
		}
		fmt.Fprintf(&b, "}\n\nfun make%s(events: %sEvents): %s = Kotlin%s(events)\n", v.Name, v.Name, v.Name, v.Name)
	}
	return []byte(b.String())
}

func stubJS(p *Package) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "// The %s package's JavaScript: what it declares, implemented on the\n// web (%s, beside it, is what asuka platform generate writes).\n", p.Name, JSFile(p))
	for _, it := range p.Interfaces {
		fmt.Fprintf(&b, "\nexport function make%s() {\n  return {\n", it.Name)
		for _, m := range it.Methods {
			var ps []string
			if m.Context {
				ps = append(ps, "signal")
			}
			for _, a := range m.Params {
				ps = append(ps, jsName(a.Name))
			}
			async := ""
			if m.Context {
				async = "async "
			}
			fmt.Fprintf(&b, "    %s%s(%s) {\n      throw new Error(\"%s.%s isn't implemented on the web yet\");\n    },\n", async, lowerCamel(m.Name), strings.Join(ps, ", "), it.Name, lowerCamel(m.Name))
		}
		b.WriteString("  };\n}\n")
	}
	for _, v := range p.Views {
		fmt.Fprintf(&b, "\nexport function make%s(events) {\n  const el = document.createElement(\"div\");\n  return {\n    el,\n", v.Name)
		for _, f := range v.Props {
			fmt.Fprintf(&b, "    set%s(value) {},\n", f.Name)
		}
		b.WriteString("  };\n}\n")
	}
	return []byte(b.String())
}

func stubC(p *Package) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "// The %s package's C: what it declares, implemented on Windows and\n// Linux (%s and .c, beside it, are what asuka platform generate\n// writes). A file named _windows.c or _linux.c is built for that target\n// only; #ifdef _WIN32 where one file differs.\n#include \"%s\"\n\n#include <stdlib.h>\n", p.Name, CHeader(p), CHeader(p))
	pre := p.Name + "_"
	for _, it := range p.Interfaces {
		n := pre + it.Name
		fmt.Fprintf(&b, "\n// Each method NULL in the vtable answers unsupported, until it's\n// written. No release: the object is freed as the app lets it go.\nstatic const %s_vtable %s_vt = {0};\n\n%s *%smake_%s(asuka_error *err) {\n\t%s *it = malloc(sizeof *it);\n\tit->vt = &%s_vt;\n\treturn it;\n}\n", n, it.Name, n, pre, it.Name, n, it.Name)
	}
	for _, v := range p.Views {
		n := pre + v.Name
		fmt.Fprintf(&b, "\n// NULL: no view on Windows and Linux yet.\n%s *%smake_%s(%s_events events) {\n\treturn NULL;\n}\n", n, pre, v.Name, n)
	}
	return []byte(b.String())
}
