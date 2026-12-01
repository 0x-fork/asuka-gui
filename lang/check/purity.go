package check

import (
	"sort"

	"github.com/egoist/asuka/lang/diag"
	"github.com/egoist/asuka/lang/syntax"
)

// What a function does, inferred (rfcs/0018): whether it writes state,
// itself or through what it calls. What the UI follows (a binding, a
// component's or a store's let, a file's let, a builder) may call only
// what writes none: it runs again whenever what it reads changes, and a
// write there would run on every change it causes.

// isBindingCtx reports whether code in a context of kind k is what the
// UI follows: computed, never a place to change state.
func isBindingCtx(k CtxKind) bool {
	switch k {
	case CtxBinding, CtxGlobal, CtxBuilder, CtxComponent, CtxStore, CtxApp:
		return true
	}
	return false
}

// checkBindingCalls reports each call, in what the UI follows, of a
// function that writes state, itself or through what it calls. A
// closure's writes are when it's called (a callback), so a lambda made
// there isn't one; a local fn's are its maker's (effects.go's
// closureUses), so they're checked here too.
func (c *Checker) checkBindingCalls(ctxs []*FuncCtx) {
	reported := map[any]bool{}
	for _, x := range ctxs {
		if !isBindingCtx(x.Kind) {
			continue
		}
		for _, call := range x.writeCalls {
			// A store made here (no f): its cleanups' writes are when it
			// goes, not now. A function named as a value (a callback) is
			// called later, by what it's given to; a call that's held (a
			// cleanup's, a method of a store a local holds) writes no
			// state the UI follows.
			if call.f == nil || call.f.Ctx == nil || call.held || reported[call.at] {
				continue
			}
			if ce, ok := call.at.(*syntax.CallExpr); !ok || c.loadCalls[ce] {
				continue
			}
			writes := c.followedWrites(call.f.Ctx)
			if len(writes) == 0 {
				continue
			}
			reported[call.at] = true
			obj, at := firstWrite(writes)
			line := c.fset.Position(at.Range().Start).Line
			c.errorf(call.at, diag.WriteInBinding, "can't call %s here: it writes %s (at line %d), and what the UI follows is computed, not changed; call it from a handler (on press { … }), a task or an effect, or compute the value without the write", call.f.name, obj.Name(), line)
		}
	}
}

// firstWrite is the write of a set that comes first in the source (by
// where it's reached), for a message that names one.
func firstWrite(writes stateSet) (Object, syntax.Node) {
	objs := make([]Object, 0, len(writes))
	for o := range writes {
		objs = append(objs, o)
	}
	sort.Slice(objs, func(i, j int) bool {
		pi, pj := writes[objs[i]].Range().Start, writes[objs[j]].Range().Start
		if pi != pj {
			return pi < pj
		}
		return objs[i].Name() < objs[j].Name()
	})
	return objs[0], writes[objs[0]]
}
