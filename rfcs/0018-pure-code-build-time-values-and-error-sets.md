# 0018: Pure code, values made at build time, and the errors a function throws

- **Status**: Built
- **Created**: 2026-12-01
- **Related**: 0012 (what the UI follows: `write-in-binding`, an
  effect's writes), 0015 (diagnostics with codes), 0017 (`optimistic`'s
  change: `optimistic-impure`), 0004 (asuka test), lang/LOWERING.md
  (constants hoisted and frozen; inlining; path loops); Roc 0.1.0
  (rtfeldman.com/roc-0.1.0: purity inference, compile-time evaluation,
  open tag unions as errors, cached tests, its build-time table), Koka's
  effect inference, Swift's typed throws (SE-0413), Go's test cache

## Summary

Roc 0.1.0 knows which functions are pure, runs what's pure and needs
nothing from the run at compile time, and infers the errors a function
can give back. Asuka has pieces of each, said separately and only
where they're written:

- `write-in-binding`, `optimistic-impure` and `effect-writes-what-it-follows`
  each check what's written in their own block. Only the last follows
  calls: `let shown = bump()`, where `bump` writes state, compiles, and
  runs `bump` again on every change it causes.
- A top-level `let` of literals is hoisted and frozen; one that's
  computed (`let re = regex.compile("[a-z")`) is computed as the app
  starts, and a mistake in it is found by whoever starts it.
- `throws` says that a function may fail, not what with: every `catch`
  chain that names its errors ends with a catch-all, and every `match`
  of an `Error` with `_`.

This RFC makes them one analysis and uses it three ways, and adds four
smaller things Roc's release does well:

1. **What a function writes, followed through calls**: a binding, a
   component's or a store's `let` and an optimistic change may call
   only what writes no state the UI follows; `platform fn`s that are pure
   say so (`pure platform fn`), which is what 2 may call.
2. **Values made at build time**: a top-level `let` whose initializer
   is pure is computed when the program is built. A throw is a compile
   error where it's written (`constant-throws`); a value made of data is
   put in the program as a constant, as a literal is, so starting the
   app doesn't compute it.
3. **The errors a function throws, inferred**: each function's set of
   error types and cases. A `catch` chain that covers the set takes
   every error, so the function around it doesn't throw; a `match` of a
   caught error over its set needs no `_`; `throws(MailError)` declares
   the set, checked; `asuka doc` shows it.
4. **Test results kept**: `asuka test` runs only the tests whose code
   changed since they last passed.
5. **Closures that aren't made**: measured for the collection methods
   that aren't loops yet (`flatMap`, `grouped(by:)`, a map's
   `mapValues` and `filter`), and not taken: as loops they saved one
   allocation per call and were no faster.
6. **Build times, measured as Roc measures them**: `asuka check`, the
   build of a module and `asuka test`, cold, warm, after a change to the
   root file and after a change to a package many import.
7. **What a dependency can reach**: `asuka.lock` records which of the
   system's packages each dependency imports (files, the network,
   processes, native code, C); `asuka add` and `asuka install` say when
   an update reaches something new, `asuka install --frozen` refuses
   it, and `asuka uses` lists them.

Roc's property tests and simulated effects were on its roadmap; Asuka
has both (`asuka test --fuzz`, `os.fake`, `command.fake`, a store's
`.fake`).

## 1. What a function does

### The facts

For each body (a function's, a method's, a closure's, a binding's), the
checker already records what it reads and writes of state, and what it
calls (effects.go: `stateReads`, `stateWrites`, `readCalls`,
`writeCalls`; reactive.go: `readsState`, spread through calls). What
it writes, itself or through what it calls (`writeSet`), is now asked of
every call in what the UI follows. Two kinds of write aren't the UI's:

- **What's held**: a write of a store's state through a local of the
  function's own (`let c = Connection(); c.options = o`, `let db = try
  sqlite.open(p); try db.migrate(…)`): the store is one it made or was
  given back, which nothing around a binding follows yet. A write
  through a parameter, `self`, a member or a `use` is the UI's.
- **A cleanup's**: it runs when its owner goes, not as the binding runs.

A file's `var` isn't followed either. A lambda's writes aren't its
maker's (it's a callback: it writes when it's called), a local fn's
are; a function named as a value isn't called there.

Whether a function is pure (no effects, no state, nothing it can't
see) isn't inferred ahead: build-time values (2) keep it as they run,
which is exact where an analysis would have to be conservative.

### Natives

A `platform fn` is a function the core implements in C (std's). The
checker can't see into one, so one is pure only when it says so:

```asuka
pure platform fn program(pattern: string) throws -> bytes
```

`pure` is a modifier only before `platform fn`, as `static` is before
`fn`: elsewhere it's a name. Std's natives that are functions of their
arguments say it (regex, bigint, encoding, hashing, URLs, CSV, TOML,
HTML, Markdown, compression, the tz database's arithmetic); the rest
(files, the clock, the device's zone, randomness, the network,
processes, logging) don't. `pure` on a native whose C reads or changes
anything else is a bug in that package, as a wrong signature is.

### Where it's checked

- **A binding, a component's or a store's `let`, a file's `let`, a
  builder** (CtxBinding, CtxGlobal, CtxBuilder, CtxComponent, CtxStore,
  CtxApp): what's written in it was already an error; a call of a
  function that writes state is now one too, `write-in-binding`, at the
  call, naming what it writes and where: `can't call bump here: it
  writes count (line 4), and what the UI follows is computed, not
  changed`.
- **An optimistic change**: its closure may read no state and write
  none, through what it calls too (`optimistic-impure`, which already
  followed calls).
- Unknown calls are trusted there, as effects.go trusts them: a binding
  that calls a closure it was given can't be checked.

Effects are allowed in a binding: `Text("{time.now()}")` and `let id =
uuid()` in a component are what they look like. What makes a binding
wrong is a write, which runs it again.

## 2. Values made at build time

A `let` is **made at build time** when:

- its initializer reads only other such `let`s, and its run reaches
  nothing that isn't pure (below);
- it's a file's or a type's (not a component's or a store's), and isn't
  already a literal (init makes those as cheaply as it reads one back);
- its type is data: numbers, bools, strings, chars, bytes, durations,
  colors, lengths, and arrays, sets, maps, tuples, optionals, structs
  and enums of them. A closure, a native object, a task, a stream or a
  load isn't.

`asuka check`, `build`, `dev`, `test` and `run` compute them: the
compiler lowers a module of their initializers alone (none of the
program's other `let`s, which they don't read), runs it on the VM
runner (asuka-run, built once and cached, as `asuka test` does) with
`-consts`, and reads back each value, or the error it threw with where.

- **A throw** is a compile error at the `let`, `constant-throws`, with
  the error's message and the line it came from: `let re =
  regex.compile("[a-z")` fails `asuka check`.
- **A value** is put in the program as its bytes (rt/consts.h), which
  init reads back (`const.load`) and freezes as it does a literal's
  (`rt.freeze`): the VM and compiled C read it, and nothing computes it
  as the program starts. One past 1 MiB is made as the program starts,
  so the program stays small.
- **A computation that runs past its budget** (2 seconds for a
  program's lets) is left to run as the program starts, as today. It's
  not an error: build-time values are what's quick to compute.
- **`panic`** (`regex.must`'s bad pattern) would end the program as it
  starts: it ends the let instead, reported as `constant-throws`.

Purity is kept by the module the runner runs, not proven ahead: in it,
a builtin that isn't pure (a `platform fn` not declared `pure`, the
clock, printing, the device's language, the UI), a read or write of a
global that isn't one of these lets (a file's var, state, the catalog),
and an instruction that makes state, effects or tasks stop the let, as a
cancellation no `catch` in it takes, and it's made as the program
starts. A let whose run reaches none of them computes what it would
then: it reads nothing that could differ, and changes nothing anyone
else sees. This is more precise than a static proof (a branch that
would log but isn't taken doesn't stop it) and can't be wrong where the
analysis of 1 is conservative (a call through an interface).

The runner writes each value by its type's descriptor, JSON's
(rt/consts.c: ints and floats as their 8 bytes, strings and bytes
length-prefixed, a collection's count and elements, a struct's fields
by its shape's field descriptors, an enum's case and payload, a tuple
with its shape's name), as hex on a line of JSON; the program's
`const.load` reads it back by the same descriptor, finding shapes by
name in its own module. Results are cached by a hash of the module of
initializers (and the runner), so `asuka dev`'s reload computes only
what changed. `@platform` and `@define` are constants by then, so each
platform's build computes its own.

The language server computes them too, as it checks a package for its
main platform, with a one-second budget: the first check starts
building the runner off its main loop and doesn't wait for it, and it
checks the open packages again once the runner is built.

`asuka check` builds the runner the first time it's needed. Without a C
compiler (no Xcode, no Zig), it says so once and checks the rest; `asuka
build` needs one anyway.

## 3. The errors a function throws

### The set

A function's **error set** is a set of entries, each an error type with
the cases it may be (all of them, or some of an enum's), and `any`:

- `throw MailError.offline` adds `MailError.offline`; `throw
  ParseError(line: 3)` adds `ParseError`; `throw e` of a value whose
  type is an error type adds that type, all its cases; `throw e` of an
  `Error`, `throw Error("…")`, adds `any`.
- A `try` call adds the callee's set: a function's inferred or declared
  set; a native's, extern's or interface method's, a closure's (a value
  of a function type): `any`.
- A `catch` removes what it takes from its body's set: a case, a type,
  or everything (`catch`, `catch e`, `catch e: Error`), and adds what
  its blocks throw.
- `throws(MailError, ParseError)` declares the set: what the body throws
  must be in it (`undeclared-error`), and callers see the declared set,
  not the body's. A package's `pub` function says its set when it wants
  to keep it stable; a native that throws only its own errors declares
  them (`platform fn readFileText(path: string) throws(FsError) -> string`).

Sets are inferred once every body is checked, as `readsState` is: a
fixpoint over calls, from empty, so recursive functions get the least
set.

A fault (integer overflow, an index out of range, dividing by zero) is
not in a set: it goes to the nearest `catch` that takes everything, or
to the `Boundary`, wherever it's raised, as it does today.

### What it changes

- **A `catch` chain that covers the set takes everything.** A `do` whose
  catches name every case its body can throw (`catch MailError.offline`
  and `catch MailError.server(code)`, of a body whose set is
  `MailError`) leaves nothing to throw: the function around it doesn't
  need `throws`, and a `catch` expression of one gives a value where
  a `try` can't go. One that leaves an entry uncaught is what it is
  today: its function throws.
- **A `match` of a caught error over its set needs no `_`.** In `catch
  e { match e { … } }`, `e`'s set is what the body throws; a match that
  covers it is exhaustive.
- **`asuka doc` and the editor's hover say it**: `fn send(m: Message)
  throws(MailError) -> Receipt`, inferred where it isn't declared.

Checking `try`s and catches stays one pass; what it can't decide before
the sets are known (a partial catch in a function that doesn't throw)
is recorded and decided after the fixpoint: the error stays when the
catch doesn't cover the body's set.

## 4. Test results kept

`asuka test` keeps, in the build cache (`tests/`), each test that
passed under a key: the hash of the bytecode of the test's function and
everything it reaches (functions and closures by what they call and
make, the shapes they make and test and those shapes' methods, which
interface calls and the runtime's hooks reach; constants, builtins and
shapes written as what they are, not their indexes, which shift as
other code changes), the module's init, app and data (every test sees
them), its stored snapshots, the runner, the platform, and the property
tests' seed and cases. A test whose key passed before isn't run: it's
reported `(cached)`, with what it printed and the run-time diagnostics
it saw then, which the run attributes to the test that was running.
`--bench`, `--fuzz`, `--cover` and `--update` always run; `--no-cache`
runs everything; `ASUKA_TEST_CACHE` moves the cache (`0`: none). The
runner takes `-only file`, the tests to run.

Because the key is the compiled code, what the optimizer folds away
doesn't count: a change that compiles to the same program keeps the
result, as it should. What a test reads that isn't code is kept with
it, as Go's cache keeps the files and variables a test opened: the
runner's `-inputs` wraps the builtins that read files and directories
(std/fs, std/sqlite's database, std/archive, std/compress), the
environment, the network and processes (core/runner/inputs.c), each
saying what it read on a line the run attributes to the test. A kept
result holds each file's and variable's fingerprint (a file's bytes'
hash, a directory's names, a variable's value, absent), and is used
only while they're the same; one that reached the network or another
program isn't kept.

## 5. Closures that aren't made: measured, not taken

An array's `map`, `filter`, `compactMap`, `reduce`, `count(where:)`,
`any`, `all`, `find` and `index(where:)` with a closure, and lazy
pipelines, were already loops (ir/seqfuse.go): the closure made once
before the loop, its calls inlined by the optimizer, and then not made
at all (Roc's zero-allocation lambdas, where they pay).

The rest were built as loops too, and measured against the runtime's
calls (`asuka test --bench`, 10,000 elements, median of 10 samples,
µs per call, the VM's then compiled C's), then taken out:

| method | loop | runtime's call |
|---|---:|---:|
| `filter` (a map's) | 296, 107 | 202, 75 |
| `mapValues` | 263, 172 | 266, 140 |
| `grouped(by:)` | 183, 99 | 176, 93 |
| `flatMap` | 528, 316 | 401, 319 |

Each saved one allocation per call (the closure) or, `grouped(by:)`'s,
3% of them, and none was faster: a loop over a map reaches each entry
through builtins (its next live entry, its key, its value), and the
runtime's C loop reaches them in place and calls the closure through a
pointer as cheaply as an inlined body runs here. They stay the
runtime's calls. Building them found a bug the runtime's `grouped(by:)`
had: with bool keys it read the packed array of its keys as values, and
panicked (fixed; testdata/programs/groups.asuka).

## 6. Build times

bench/tools measures `asuka check`, `asuka build`'s module (the
bytecode a player loads) and `asuka test` on the repository's biggest
packages and apps in four states: cold (no cache), warm (nothing
changed), the root file changed, and a file many packages import
changed; the median of runs as instructions retired and wall time,
tabulated in bench/tools/README.md, run by `bench/tools/matrix.sh`.

## 7. What a dependency can reach

A package reaches the system through std's and the platform SDK's
packages, its native code and its C. `asuka.lock` (now version 2)
records, per locked package, what it uses of them, from its sources'
imports and declarations (not its tests') and its manifest
(internal/pkgs/uses.go):

| `uses` | From |
|---|---|
| `fs` | `std/fs`, `std/sqlite`, `std/storage`, and the std packages that import them (std/http, std/archive, std/compress...) |
| `net` | `std/net`, and what imports it (std/http, std/websocket...) |
| `process` | `std/os`, `std/command`, and what imports them (std/flag, std/term) |
| `native` | `platform/…`, a `platform interface` or `platform component` |
| `c` | `extern fn`, `extern type`, `extern struct`, `[c]` |

A std package's uses are its own and its imports', read from std's
sources, so a new std package that wraps std/fs is `fs` without a
table to keep. `asuka add` and `asuka install` print what a new package
uses, and what an update uses that its locked version didn't:
`@acme/charts 1.3.0 now uses (it was 1.2.0) net (std/http)`. `asuka
install --frozen` (CI) changes nothing, and fails when the lock doesn't
answer `asuka.toml` or a package uses what the lock doesn't say (a lock
of version 1, which didn't record uses, isn't held to it). `asuka uses`
lists each package's; `asuka uses net`, the packages that use the
network and what in them does.

## Not taken

- **A `!` on names that have effects.** Asuka's callers already mark
  what matters at a call (`try`, `await`); the compiler says which
  function did what in its errors and hover.
- **Inference without annotations, structural records and tags.** A
  signature said is what the reader and the errors lean on.
- **A pipe operator**: methods and `extend` already chain.
- **Opportunistic mutation**: copy on write already changes a value in
  place when one place holds it.
