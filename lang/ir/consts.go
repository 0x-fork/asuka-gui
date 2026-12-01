package ir

import (
	"strings"

	bc "github.com/egoist/asuka/lang/bytecode"
	"github.com/egoist/asuka/lang/check"
)

// Values made at build time (rfcs/0018). A program is lowered twice when
// they're on: first a module whose init makes only the lets that may be
// made at build time (Options.ConstEval), each in a handler of its own
// that passes its value to const.dump (or what it threw to const.fail),
// which asuka-run -consts runs; then the program, whose init reads each
// value the runner made back (const.load, Options.Consts) instead of
// computing it.
//
// Purity is kept by the module, not proven: in it, every builtin that
// isn't a function of its arguments (the clock, files, the network, the
// device's language, printing, a platform fn not declared pure), every
// read or write of a global that isn't one of the lets made there or a
// constant init.strings made (a file's var or state, the catalog), and
// every instruction that makes state, effects or tasks, is const.trap,
// which stops that let (a cancellation, which no catch takes). A let
// whose run reaches none of them computes, at build time, what it would
// as the program starts: what it reads is the same, and it changes
// nothing anyone else sees.

// ConstLets are the lets the ConstEval module makes, in the order the
// runner reports them (its lines' "i").
func (p *Program) ConstLets() []*check.Global { return p.l.constLets }

// constCandidates are the lets the ConstEval module makes, deps first:
// constants (not state, a memo or a var) whose type is data and whose
// dependencies are such lets too. made says which are worth making at
// build time, and so reported (const.dump): those whose initializer
// isn't a literal, which init makes as cheaply as it reads one back.
func (l *Lowerer) constCandidates() (lets []*check.Global, made map[*check.Global]bool) {
	made = map[*check.Global]bool{}
	state := map[*check.Global]int{} // 1 visiting, 2 a candidate, 3 not
	var visit func(g *check.Global) bool
	visit = func(g *check.Global) bool {
		switch state[g] {
		case 1, 3:
			return false
		case 2:
			return true
		}
		state[g] = 1
		ok := g.Kind == check.ConstGlobal && g.Value != nil && !check.HasTypeParams(g.Type) && isData(g.Type, map[*check.TypeName]bool{})
		for _, d := range g.Deps() {
			if !visit(d) {
				ok = false
			}
		}
		if !ok {
			state[g] = 3
			return false
		}
		state[g] = 2
		lets = append(lets, g)
		made[g] = !l.constLiteral(g.Value, false)
		return true
	}
	for _, p := range l.prog.Packages {
		for _, g := range p.Globals {
			visit(g)
		}
	}
	return lets, made
}

// isData reports whether values of t are data the runner can write and
// the program read back (rt/consts.h): numbers, bools, strings, chars,
// bytes, durations, colors and lengths, and arrays, sets, maps, tuples,
// optionals, structs and enums made of them. A closure, an interface's
// value, a store, a view, a native object or a load isn't.
func isData(t check.Type, seen map[*check.TypeName]bool) bool {
	switch x := t.(type) {
	case *check.Basic:
		switch x {
		case check.Int, check.Float, check.Bool, check.String, check.Bytes, check.Char, check.Duration, check.Color, check.Length,
			check.I8, check.I16, check.I32, check.U8, check.U16, check.U32, check.U64:
			return true
		}
		return false
	case *check.Optional:
		return isData(x.Elem, seen)
	case *check.Array:
		return isData(x.Elem, seen)
	case *check.Set:
		return isData(x.Elem, seen)
	case *check.Map:
		return isData(x.Key, seen) && isData(x.Elem, seen)
	case *check.Tuple:
		for _, e := range x.Elems {
			if !isData(e, seen) {
				return false
			}
		}
		return true
	case *check.Named:
		if seen[x.Obj] {
			return true // it holds itself: what else it holds says
		}
		seen[x.Obj] = true
		s := x.Subst()
		switch x.Obj.Kind {
		case check.StructType:
			if x.Obj.IsError {
				return false
			}
			for _, f := range x.Obj.Fields {
				if !isData(s.Apply(f.Type), seen) {
					return false
				}
			}
			return true
		case check.EnumType:
			for _, k := range x.Obj.Cases {
				for _, p := range k.Params {
					if !isData(s.Apply(p), seen) {
						return false
					}
				}
			}
			return true
		}
	}
	return false
}

// constsInit is the ConstEval module's init: each candidate let, deps
// first, made in a handler of its own, then const.dump of its value; a
// throw, const.fail. A let whose dependency failed isn't made; a literal
// one is made (what the others read) but not reported.
func (l *Lowerer) constsInit(b *fb) {
	l.stringsFn = l.newFunc("init.strings", "", 0, bc.KVoid)
	b.emit(op("CALL"), bc.None, l.stringsFn.idx, 0, 0)
	lets, report := l.constCandidates()
	l.constInits = lets
	ok := map[*check.Global]int{}
	for _, g := range lets {
		r := b.local(bc.KBool)
		b.emit(op("KSMALL"), r, 0)
		ok[g] = r
		skip := b.f.NewLabel()
		for _, d := range g.Deps() {
			if dr, isLet := ok[d]; isLet {
				b.emitJump(op("JF"), dr, skip)
			}
		}
		i := -1
		if report[g] {
			i = len(l.constLets)
			l.constLets = append(l.constLets, g)
		}
		desc := l.desc(g.Type)
		b.catchAll(func() {
			l.initGlobal(b, g)
			mark := b.mark()
			if i >= 0 {
				k := l.kind(g.Type)
				v := b.temp(k)
				b.emit(op("GGET"), v, l.global(g), int(k))
				b.callB("const.dump", bc.KVoid, v, b.kstr(desc), b.konst(int64(i)))
			}
			b.emit(op("KSMALL"), r, 1)
			b.release(mark)
		}, func(e int) {
			mark := b.mark()
			b.callB("const.fail", bc.KVoid, e, b.konst(int64(i)))
			b.release(mark)
		})
		b.f.Place(skip)
	}
	b.emit(op("RET0"))
}

// catchAll runs body with a handler that takes any error (a
// cancellation too) into a register for onError, and goes on after it.
func (b *fb) catchAll(body func(), onError func(e int)) {
	start, end, target, after := b.f.NewLabel(), b.f.NewLabel(), b.f.NewLabel(), b.f.NewLabel()
	u := b.untracks
	b.f.Place(start)
	body()
	b.f.Place(end)
	b.jmp(after)
	b.f.Place(target)
	e := b.temp(bc.KRef)
	b.catchAt(e, u)
	onError(e)
	b.f.Place(after)
	b.f.Handlers = append(b.f.Handlers, Handler{Start: start, End: end, Target: target})
}

// trapImpure makes what isn't pure in the ConstEval module const.trap.
func (l *Lowerer) trapImpure() {
	allowed := map[int32]bool{}
	for _, g := range l.constInits {
		allowed[int32(l.global(g))] = true
	}
	for _, in := range l.stringsFn.f.Code {
		if in.Op == op("GSET") {
			allowed[in.Args[0]] = true // a constant init.strings makes
		}
	}
	trap := int32(l.builtin("const.trap"))
	// A builtin that isn't pure is const.trap by name, so its calls stop
	// there, and the runner needn't have it (a platform's, a package's C).
	for i, name := range l.mod.Builtins {
		switch {
		case name == "panic":
			// What would end the program as it starts ends the let, an
			// error the build reports.
			l.mod.Builtins[i] = "const.panic"
		case !l.pureBuiltin(name):
			l.mod.Builtins[i] = "const.trap"
		}
	}
	gget, gset, gtake, callb := op("GGET"), op("GSET"), op("GTAKE"), op("CALLB")
	stateful := map[bc.Op]bool{}
	for _, name := range []string{"CELL", "CELLK", "FOLLOWK", "MEMO", "EFFECT", "RENDER", "CLEANUP", "TASK", "AWAIT", "YIELD", "BATCH", "CALLU"} {
		stateful[op(name)] = true
	}
	trapped := func(dst int32) Instr {
		return Instr{Op: callb, Args: [5]int32{dst, trap, 0, 0}}
	}
	for _, f := range l.out.Funcs {
		for i := range f.Code {
			in := &f.Code[i]
			line := in.Line
			switch {
			case in.Op == gget || in.Op == gtake:
				if !allowed[in.Args[1]] {
					*in = trapped(in.Args[0])
				}
			case in.Op == gset:
				if !allowed[in.Args[0]] {
					*in = trapped(int32(bc.None))
				}
			case stateful[in.Op]:
				*in = trapped(int32(bc.None))
			}
			in.Line = line
		}
	}
}

// pureBuiltin reports whether the builtin name is a function of its
// arguments alone: the language's operations on its values (strings,
// arrays, maps, sets, bytes, numbers, chars, durations, colors, lazy
// sequences, JSON's), and the native fns declared pure. Not the clock,
// randomness, printing, the device's language, the UI, tasks, or any
// other platform fn.
func (l *Lowerer) pureBuiltin(name string) bool {
	if l.pureNatives[name] {
		return true
	}
	if l.nativeNames[name] {
		return false // a platform fn that isn't declared pure
	}
	switch name {
	case "const.dump", "const.fail", "const.trap", "const.panic", "rt.freeze", "error", "error.message", "error.text", "show.text":
		return true
	case "math.random", "math.random_int", "math.seed":
		return false
	}
	dot := strings.IndexByte(name, '.')
	if dot < 0 {
		return false
	}
	switch name[:dot] {
	case "str", "arr", "set", "map", "bytes", "char", "int", "dur", "color", "len", "length", "unicode", "seq", "tree", "json", "math", "hash", "show":
		return true
	}
	return false
}
