package check

import (
	"sort"
	"strings"

	"github.com/egoist/asuka/lang/diag"
	"github.com/egoist/asuka/lang/syntax"
)

// The errors a function throws, inferred (rfcs/0018): each function's
// error set, from what it throws, what it calls with try, and what its
// catches take. A catch chain that takes every error its body can throw
// takes everything: the function around it needn't throw. A fault (an
// overflow, an index out of range) isn't in a set: only a catch that
// takes everything takes one, and one nothing takes goes to the
// Boundary, as it always has.
//
// The sets are known once every body is checked (a fixpoint over the
// calls, from empty), so what a partial catch leaves is decided then:
// throwHere records the error it would report (a pendingThrow) instead
// of reporting it, and finishErrors reports it only when something its
// catches don't take can reach it.

// An ErrorSet is what errors may leave a body: error types, each with
// the cases it may be (nil: any of them; a struct's are nil), and Any,
// an error of any type (Error("…"), a native's, a closure's).
type ErrorSet struct {
	Any   bool
	Types map[*TypeName]map[string]bool
}

// IsEmpty reports whether nothing can leave.
func (s ErrorSet) IsEmpty() bool { return !s.Any && len(s.Types) == 0 }

// add puts t's cases (none: all of them) in s, and reports whether s grew.
func (s *ErrorSet) add(t *TypeName, cases map[string]bool) bool {
	if s.Types == nil {
		s.Types = map[*TypeName]map[string]bool{}
	}
	have, ok := s.Types[t]
	switch {
	case !ok:
		var cs map[string]bool
		if cases != nil {
			cs = map[string]bool{}
			for k := range cases {
				cs[k] = true
			}
		}
		s.Types[t] = cs
		return true
	case have == nil:
		return false
	case cases == nil:
		s.Types[t] = nil
		return true
	}
	grew := false
	for k := range cases {
		if !have[k] {
			have[k] = true
			grew = true
		}
	}
	if grew && t.Kind == EnumType && len(have) == len(t.Cases) {
		s.Types[t] = nil // every case: the type
	}
	return grew
}

// union puts o in s, and reports whether s grew.
func (s *ErrorSet) union(o ErrorSet) bool {
	grew := false
	if o.Any && !s.Any {
		s.Any = true
		grew = true
	}
	for t, cs := range o.Types {
		if s.add(t, cs) {
			grew = true
		}
	}
	return grew
}

// String says s as a throws clause does: MailError.offline, ParseError;
// "any error" when it's Any.
func (s ErrorSet) String() string {
	if s.Any {
		return "any error"
	}
	var parts []string
	for t, cs := range s.Types {
		if cs == nil {
			parts = append(parts, t.name)
			continue
		}
		for k := range cs {
			parts = append(parts, t.name+"."+k)
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

// Names lists the error types in s as code in package from writes them
// (a doc's throws(…)): MailError, fs.FsError.
func (s ErrorSet) Names(from *Package) []string {
	var out []string
	for t := range s.Types {
		n := t.name
		if t.Pkg != nil && t.Pkg != from && !t.Pkg.Prelude {
			n = t.Pkg.Name + "." + n
		}
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// An errTake is what a catch clause takes: an error type, one of its
// cases or all of them; or everything.
type errTake struct {
	all bool
	typ *TypeName
	cas string // "": every case
}

// An errSrc is where a body's errors come from, as it's checked: what it
// throws itself, the functions it calls with try, and the catch regions
// in it, each what its body lets out less what its clauses take.
type errSrc struct {
	lits  ErrorSet
	calls []*Function
	subs  []*errRegion
}

// An errRegion is a do's or a catch expression's body under clauses that
// don't take everything (clauses set), or a try's operand (none: it
// groups what a pendingThrow is about).
type errRegion struct {
	body    errSrc
	clauses []*syntax.CatchClause
	all     bool // try?: it takes everything
}

// A pendingThrow is an error throwHere would have reported at a site in
// a partial catch: reported once the sets are known, if anything that
// can leave the site isn't taken by the catches open around it.
type pendingThrow struct {
	at      syntax.Node
	msg     string
	src     *errSrc
	regions []*errRegion // innermost last
}

// errTarget is where what may leave the code being checked goes: the
// innermost region open in the current body, or the body's own.
func (c *Checker) errTarget() *errSrc {
	x := c.ctx
	if x == nil {
		return nil
	}
	if n := len(x.errRegions); n > 0 {
		return &x.errRegions[n-1].body
	}
	return &x.errs
}

// openRegion opens a region in the current body (clauses nil: a try's
// operand); closeRegion closes it, its errors its parent's.
func (c *Checker) openRegion(clauses []*syntax.CatchClause) *errRegion {
	if c.ctx == nil {
		return nil
	}
	r := &errRegion{clauses: clauses}
	c.ctx.errRegions = append(c.ctx.errRegions, r)
	return r
}

func (c *Checker) closeRegion(r *errRegion) {
	if r == nil || c.ctx == nil || len(c.ctx.errRegions) == 0 {
		return
	}
	c.ctx.errRegions = c.ctx.errRegions[:len(c.ctx.errRegions)-1]
	if t := c.errTarget(); t != nil {
		t.subs = append(t.subs, r)
	}
}

// noteCallErrors records a tried call's errors: f's set, or any error
// for what isn't a function the compiler sees into (a closure, an
// interface's method, a builtin).
func (c *Checker) noteCallErrors(f *Function) {
	t := c.errTarget()
	if t == nil {
		return
	}
	if f == nil || f.Decl == nil || f.Decl.Native.IsValid() || f.Decl.Extern.IsValid() {
		if f != nil && f.declared != nil {
			t.lits.union(*f.declared)
			return
		}
		t.lits.Any = true
		return
	}
	if !contains(t.calls, f) {
		t.calls = append(t.calls, f)
	}
}

// thrownErrors is what throw value throws: a case of an error enum, an
// error type's value, or any error (an Error).
func (c *Checker) thrownErrors(value syntax.Expr) ErrorSet {
	var s ErrorSet
	x := unparen(value)
	if ce, ok := x.(*syntax.CallExpr); ok {
		x = unparen(ce.Fun)
	}
	switch x.(type) {
	case *syntax.MemberExpr, *syntax.ImplicitMember:
		if sel := c.info.Selections[x]; sel != nil && sel.Kind == SelCase && sel.Case != nil && sel.Case.Owner != nil && sel.Case.Owner.IsError {
			s.add(sel.Case.Owner, map[string]bool{sel.Case.Name: true})
			return s
		}
	}
	if n, ok := c.info.Types[value].(*Named); ok && n.Obj.IsError && n.Obj != c.errT {
		s.add(n.Obj, nil)
		return s
	}
	s.Any = true
	return s
}

// takes is what a clause takes, from what its check recorded.
func (c *Checker) takes(cl *syntax.CatchClause) errTake {
	ci := c.info.Catches[cl]
	if ci == nil || ci.All {
		return errTake{all: true}
	}
	if ci.Case != nil {
		// A case whose payload's patterns only bind takes the case; one
		// that tests a payload (catch MailError.server(500)) takes some
		// of it, which covers nothing whole.
		if p, ok := cl.Pattern.(*syntax.CasePat); ok {
			for _, a := range p.Args {
				switch a.(type) {
				case *syntax.BindPat, *syntax.WildcardPat:
				default:
					return errTake{}
				}
			}
		}
		return errTake{typ: ci.Type, cas: ci.Case.Name}
	}
	if ci.Type != nil {
		return errTake{typ: ci.Type}
	}
	return errTake{}
}

// letOut is what a region lets out: its body's, less what it takes.
func (c *Checker) letOut(r *errRegion) ErrorSet {
	if r.all {
		return ErrorSet{}
	}
	return c.minus(c.eval(&r.body), r.clauses)
}

// minus is s less what clauses take.
func (c *Checker) minus(s ErrorSet, clauses []*syntax.CatchClause) ErrorSet {
	out := ErrorSet{Any: s.Any}
	for t, cs := range s.Types {
		out.add(t, cs)
	}
	for _, cl := range clauses {
		tk := c.takes(cl)
		switch {
		case tk.all:
			return ErrorSet{}
		case tk.typ == nil:
		case tk.cas == "":
			delete(out.Types, tk.typ)
		default:
			cs, ok := out.Types[tk.typ]
			if !ok {
				continue
			}
			if cs == nil {
				cs = map[string]bool{}
				for _, k := range tk.typ.Cases {
					cs[k.Name] = true
				}
				out.Types[tk.typ] = cs
			}
			delete(cs, tk.cas)
			if len(cs) == 0 {
				delete(out.Types, tk.typ)
			}
		}
	}
	if len(out.Types) == 0 {
		out.Types = nil
	}
	return out
}

// eval is what src lets out, with the functions' sets as known so far.
func (c *Checker) eval(src *errSrc) ErrorSet {
	var s ErrorSet
	s.union(src.lits)
	for _, f := range src.calls {
		s.union(f.Errors())
	}
	for _, r := range src.subs {
		s.union(c.letOut(r))
	}
	return s
}

// Errors is the set of errors f may throw: what its throws(…) declares,
// else what its body lets out (once the program is checked); any error
// for a native's or an extern's.
func (f *Function) Errors() ErrorSet {
	if f.declared != nil {
		return *f.declared
	}
	if f.Decl != nil && (f.Decl.Native.IsValid() || f.Decl.Extern.IsValid()) {
		if f.Sig != nil && f.Sig.Throws {
			return ErrorSet{Any: true}
		}
		return ErrorSet{}
	}
	return f.errors
}

// allFuncs is every function of the program's packages: top-level,
// types' methods and static fns, extensions', in a stable order.
func (c *Checker) allFuncs() []*Function {
	var fns []*Function
	seen := map[*Function]bool{}
	add := func(f *Function) {
		if !seen[f] {
			seen[f] = true
			fns = append(fns, f)
		}
	}
	sorted := func(m map[string]*Function) {
		names := make([]string, 0, len(m))
		for n := range m {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			add(m[n])
		}
	}
	for _, p := range c.pkgs {
		for _, f := range p.Funcs {
			add(f)
		}
		for _, t := range p.Types {
			sorted(t.Methods)
			sorted(t.Statics)
		}
		for _, x := range p.Exts {
			sorted(x.Methods)
			sorted(x.Statics)
		}
	}
	return fns
}

// finishErrors works out every function's set, then reports the errors
// partial catches left pending that something can reach, and what a
// declared set doesn't say.
func (c *Checker) finishErrors(fns []*Function) {
	for changed := true; changed; {
		changed = false
		for _, f := range fns {
			if f.Ctx == nil || f.declared != nil {
				continue
			}
			s := c.eval(&f.Ctx.errs)
			if f.errors.union(s) {
				changed = true
			}
		}
	}
	for _, p := range c.pendingThrows {
		s := c.eval(p.src)
		for i := len(p.regions) - 1; i >= 0 && !s.IsEmpty(); i-- {
			if p.regions[i].all {
				s = ErrorSet{}
				break
			}
			s = c.minus(s, p.regions[i].clauses)
		}
		if !s.IsEmpty() {
			c.errorf(p.at, diag.UnhandledError, "%s (%s gets past them)", p.msg, s)
		}
	}
	for _, m := range c.pendingMatches {
		s := c.minus(c.eval(&m.caught.region.body), m.caught.before)
		left := c.uncovered(s, m.arms)
		if s.Any || !left.IsEmpty() {
			what := "any error"
			if !s.Any {
				what = left.String()
			}
			c.errorf(m.at, diag.NonExhaustiveMatch, "%s (%s can reach it)", m.msg, what)
			continue
		}
		// Every error the body throws has its arm; a fault, which no set
		// has, goes on as it came (MatchInfo.Rethrow).
		m.info.Rethrow = true
	}
	for _, f := range fns {
		if f.declared == nil || f.Ctx == nil {
			continue
		}
		body := c.eval(&f.Ctx.errs)
		extra := ErrorSet{Any: body.Any && !f.declared.Any}
		for t, cs := range body.Types {
			dcs, ok := f.declared.Types[t]
			if f.declared.Any || ok && dcs == nil {
				continue
			}
			if !ok {
				extra.add(t, cs)
				continue
			}
			for k := range cs {
				if !dcs[k] {
					extra.add(t, map[string]bool{k: true})
				}
			}
			if cs == nil {
				extra.add(t, nil)
			}
		}
		if !extra.IsEmpty() {
			c.errorf(f.Decl.Name, diag.UndeclaredError, "%s throws %s, which its throws(%s) doesn't say: add it, or catch it in %s", f.name, extra, f.declared, f.name)
		}
	}
}

// A caughtVar is what a catch clause that takes everything binds: the
// errors its do's body may throw, less those the clauses before it take.
type caughtVar struct {
	region *errRegion
	before []*syntax.CatchClause
}

// A pendingMatch is a match of a caught error without _, decided once
// the sets are known: exhaustive when its arms take every error the
// body may throw.
type pendingMatch struct {
	at     syntax.Node
	msg    string
	arms   []*syntax.MatchArm
	caught caughtVar
	info   *MatchInfo
}

// deferMatch reports whether a match over subject that isn't exhaustive
// is one of a caught error, which finishErrors decides.
func (c *Checker) deferMatch(n syntax.Node, subject syntax.Expr, arms []*syntax.MatchArm, mi *MatchInfo, msg string) bool {
	id, ok := unparen(subject).(*syntax.Ident)
	if !ok {
		return false
	}
	v, ok := c.info.Uses[id].(*Var)
	if !ok {
		return false
	}
	cv, ok := c.caught[v]
	if !ok {
		return false
	}
	c.pendingMatches = append(c.pendingMatches, pendingMatch{at: n, msg: msg, arms: arms, caught: cv, info: mi})
	return true
}

// uncovered is what of s no arm takes whole: an arm without a guard
// whose pattern is a case of an error enum (its payload only bound), or
// a type test of an error type (x: T, T(…) only bound).
func (c *Checker) uncovered(s ErrorSet, arms []*syntax.MatchArm) ErrorSet {
	var clauses []errTake
	for _, a := range arms {
		if a.Guard != nil {
			continue
		}
		if tk, ok := c.armTakes(a.Pattern); ok {
			clauses = append(clauses, tk)
		}
	}
	out := ErrorSet{Any: s.Any}
	for t, cs := range s.Types {
		out.add(t, cs)
	}
	for _, tk := range clauses {
		out = out.without(tk)
	}
	return out
}

func (c *Checker) armTakes(p syntax.Pattern) (errTake, bool) {
	onlyBinds := func(args []syntax.Pattern) bool {
		for _, a := range args {
			switch a.(type) {
			case *syntax.BindPat, *syntax.WildcardPat:
			default:
				return false
			}
		}
		return true
	}
	switch p := p.(type) {
	case *syntax.WildcardPat, *syntax.BindPat:
		return errTake{all: true}, true
	case *syntax.TypedPat:
		if tt := c.info.TypeTests[p]; tt != nil && tt.Type != nil {
			return errTake{typ: tt.Type.Obj}, true
		}
	case *syntax.CasePat:
		if !onlyBinds(p.Args) {
			return errTake{}, false
		}
		if k := c.info.Cases[p]; k != nil && k.Owner != nil {
			return errTake{typ: k.Owner, cas: k.Name}, true
		}
		if tt := c.info.TypeTests[p]; tt != nil && tt.Type != nil {
			return errTake{typ: tt.Type.Obj}, true
		}
	}
	return errTake{}, false
}

// without is s less what tk takes.
func (s ErrorSet) without(tk errTake) ErrorSet {
	if tk.all {
		return ErrorSet{}
	}
	if tk.typ == nil {
		return s
	}
	cs, ok := s.Types[tk.typ]
	if !ok {
		return s
	}
	if tk.cas == "" {
		delete(s.Types, tk.typ)
		return s
	}
	if cs == nil {
		cs = map[string]bool{}
		for _, k := range tk.typ.Cases {
			cs[k.Name] = true
		}
		s.Types[tk.typ] = cs
	}
	delete(cs, tk.cas)
	if len(cs) == 0 {
		delete(s.Types, tk.typ)
	}
	return s
}

// noteClauses records which region each of a do's clauses is of.
func (c *Checker) noteClauses(clauses []*syntax.CatchClause, r *errRegion) {
	if r == nil {
		return
	}
	if c.clauseRegion == nil {
		c.clauseRegion = map[*syntax.CatchClause]*errRegion{}
	}
	for _, cl := range clauses {
		c.clauseRegion[cl] = r
	}
}

// noteCaught records v, what the clause cl that takes everything binds:
// the errors of its region's body the clauses before it don't take.
func (c *Checker) noteCaught(cl *syntax.CatchClause, v *Var) {
	r := c.clauseRegion[cl]
	if r == nil || v == nil {
		return
	}
	var before []*syntax.CatchClause
	for _, x := range r.clauses {
		if x == cl {
			break
		}
		before = append(before, x)
	}
	if c.caught == nil {
		c.caught = map[*Var]caughtVar{}
	}
	c.caught[v] = caughtVar{region: r, before: before}
}
