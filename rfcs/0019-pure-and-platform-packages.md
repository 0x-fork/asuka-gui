# 0019: Pure packages, platform packages, and packages from repositories

- **Status**: Built
- **Created**: 2026-12-02
- **Related**: 0018 (what a dependency reaches), docs/packages.md,
  docs/native.md; Roc's platforms and packages (rtfeldman.com/roc-0.1.0),
  Go's modules

## Summary

- **A package is pure or a platform package**, and the CLI tells which
  from what's in it. A **platform package** calls platform code: it
  declares some (`platform fn`, `platform interface`, `platform
  component`, `extern fn`, `[c]`), or it uses a package that does. Every
  other package is **pure**: it computes, defines types and builds UI,
  and reaches nothing outside the program.
- **std is pure.** What does I/O in std today (files, HTTP, the clock...)
  moves to `platform/`, beside the SDK (`platform/camera`, `platform/maps`).
- **A dependency is a repository at a version, with its files' hash.** No
  registry, no ranges, no resolution, no lock file, nothing to upload:
  publishing is pushing a tag.

```toml
# asuka.toml
[dependencies]
charts = "https://github.com/acme/charts@v1.3.0#sha256:9f2c…"
maps = "https://github.com/acme/maps@v2.1.0#sha256:41ab…"
```

```text
$ asuka add https://github.com/acme/maps
added maps 2.1.0: a platform package (it declares platform components: Swift, Kotlin, JavaScript)
```

## Why

- Today any dependency can post what it's shown, read files, run
  programs or ship native code, and nothing says so. A package's kind
  says it: pure packages can't do any of it, and a platform package is
  named as one, with what makes it one, when it's added and when an
  update makes it one.
- std mixes the two: `std/json` and `std/fs` look alike to an importer.
- The package manager is the most tooling with the least to do with the
  language: npm's registry and auth, ranges, minimal version selection,
  aliases for second majors, a lock file. A repository, a tag and a hash
  replace it.

## Pure packages and platform packages

A package is a **platform package** when:

- it declares platform code: a `platform fn`, `platform interface` or
  `platform component`, an `extern fn`, or a `[c]` table; or
- it imports one: a `platform/…` package, or a dependency that's a
  platform package, however deep.

Every other package is **pure**. Nothing in `asuka.toml` says which:
the CLI works it out from the files, and says so, with why:

- `asuka add` says what it added is a platform package, and what makes it
  one ("it imports platform/http", "it declares platform components:
  Swift, Kotlin"), as does `asuka update` when a new version becomes
  one;
- `asuka pkg check` and `asuka doc` say which a package is;
- the editor's hover on an import says it too.

Apps and programs are what they are today: they import what they need,
platform packages included.

A package stays pure by taking what it needs of the world from its
caller, a function or a value, rather than importing it:

```asuka
// charts: pure. What it fetches with, it's given.
pub fn load(url: string, get: async fn(string) throws -> bytes) async throws -> Series { … }

// The app: the effect, handed in.
import platform/http
import charts

component Sales {
  let series = load charts.load("https://…", get: http.getBytes)
  charts.LineChart(series.value ?? .empty)
}
```

What a pure package gets for being one:

- **Values made at build time** (0018): its `let`s of data are made at
  build time, all of them.
- **Tests**: what it needs is an argument; its tests pass fakes.
- **Trust**: it can't reach anything, whoever wrote it.

UI isn't platform code: components, state, tasks and the prelude's
elements (`Text`, `Column`, `Button`...) are the language's, which every
target's host draws, so a chart package is pure. A package that declares
a new element of its own (a `platform component MapView`, drawn by each
target's host) is a platform package.

## The standard library is pure

`std/` holds only pure packages; what does I/O moves to `platform/`.

| Stays in `std/` (pure) | Moves to `platform/` |
|---|---|
| json, toml, csv, url, encoding, regex, html, template, markdown, decimal, bigint, collections, semver, qrcode, chart, base (headless components), svg (parsing, and its views: drawing isn't I/O) | fs, os, command, net, http, websocket, sqlite, store (preferences), storage (values kept with store), watch, log, lottie (its player loads files) |
| time: `Time`, zones by name (the tz database is compiled in; UTC unless a call says), arithmetic, parsing, formatting, the date picker | **platform/clock**: `now()`, `monotonic()`, `since`, the device's zone (`zone()`), tickers |
| i18n: the language the app shows (the UI's state, as `environment()` is: the core keeps and tracks it), and numbers, currencies, dates (on their own clock) and relative times (seen from a `now` given) written its way | **platform/locale**: the user's languages and regional formats, choosing the app's language (`set`, kept where the system keeps it) |
| crypto: hashes, HMAC, HKDF, PBKDF2, ciphers, signatures, key and password hashing given their random bytes (a key from its seed through an HMAC-DRBG; RSA-PSS's salt made from the key and the message, as RFC 6979 makes ECDSA's nonce) | **platform/random**: numbers, choices, shuffles, `bytes(n)`, `uuid()` (and std/math's `random` moves here) |
| archive, compress: of bytes | their files' forms, streamed: **platform/fs**'s |
| flag: a command line read into a struct, the arguments given (`flag.parse<T>(args)` throws what it would print) | platform/os's `args()`, and `os.flags<T>()`: the process's own, read by flag, printed and exited on as a tool does |
| text (term's pure half): widths, padding, tables, styled text | **platform/term**: the terminal's size, its colors, prompts |

Where an effect sat inside something pure, the API changes: markdown's
view reports a tapped link (`on link(url)`) instead of opening it;
svg's `load` (an HTTP fetch, a file) goes, for `parse` of what the app
fetched; `time.Picker` takes its `value` (no `now()` default) and
`time.RangePicker` its `zone`; chart's time axis is on its dates' zone;
`BigInt.random` takes its random bytes; a zip's times are UTC's, as Go
reads them.

std's own views (svg's, the picker) are platform components every
target's host draws, part of the language as the prelude's elements
are; what the UI runtime does for every target (a screen reader's
announcement, the language shown) is the language's too; and std's
functions the core implements in C are `pure platform fn`s: none of
them makes a std package a platform package. What reads the world (a
clock, a zone, a file, the network, randomness, the device's settings)
is a platform package's.

## Words

| Today | Becomes |
|---|---|
| native package | **platform package**: a package that calls platform code |
| `platform fn`, `platform interface`, `platform component` | **`platform fn`**, `platform interface`, `platform component`: a declaration whose body is the platform's code |
| platform (iOS, Android, macOS...) | **target**: `asuka build --target ios`, `@target == .linux` |
| `asuka native generate` | **`asuka platform generate`** |

`platform` is a keyword only before `fn`, `async`, `interface`,
`component` or `(prefix)`; elsewhere it's a name, and `import
platform/camera` is unchanged. `native` stops being a keyword. `extern
fn` stays: it calls a C symbol directly, with C's types (RFC 0008). A
file's target suffix (`tray_linux.asuka`) and "host" (a target's
implementation of the core's contract) don't change.

## Dependencies

```toml
[dependencies]
charts = "https://github.com/acme/charts@v1.3.0#sha256:9f2c…"
icons = "https://github.com/acme/mono@v2.0.1/icons#sha256:41ab…"   # a package in a directory of the repository
colors = "../colors"                                               # a directory beside it: working on both at once
```

- A dependency is a git repository's URL, a tag or a commit after `@`,
  the package's directory when it isn't the root (whose versions are
  tagged `icons/v2.0.1`, as Go tags a module in a directory), and the
  hash of its files after `#`. Its line is under the package's name, a
  word (`charts`, `ui_kit`), which is what code imports (`import
  charts`): no scopes, as no registry needs them.
- **The hash is of the files**: SHA-256 over each file's path and
  contents in the package's directory, in sorted order, as Go's module
  hashes are (a line per file, its contents' SHA-256 and its path; the
  SHA-256 of the lines). It's the same however the files arrive
  (GitHub's tarball of the tag, `git`, a plain `.tar.gz` of them),
  unlike an archive's own bytes (GitHub's changed in 2023). A moved tag
  or a changed download doesn't match, and nothing from it is used; the
  cache is by hash, so files once checked are used again offline.
- The CLI fetches a GitHub, GitLab or Codeberg tag as their tarball (one
  request, no git), any other repository with `git`, and keeps each
  package's files in the build cache by hash, once per computer; with
  everything cached, a project builds offline.
- Nothing is resolved: what `asuka.toml` names is what's built, and the
  hashes are the lock.
- Two packages naming one package (by its `name`) at the same version
  share it; at different ones, it's an error naming both and who brings
  each. The app settles it by naming the package itself, which every
  package in the build then gets.
- A path (`"../colors"`) is for working on two packages at once; a
  published package can't have one.
- Private repositories: `~/.netrc`, and `GITHUB_TOKEN` for GitHub's.

## Publishing a package

Publishing is tagging a version and pushing the tag. `asuka pkg publish`
does it after checking the package:

```text
$ cd charts && asuka pkg publish
checked  charts 1.3.0: pure, its tests passed, every pub declaration documented
tagged   v1.3.0 (3f9a2c1), pushed to origin
add it with:
  asuka add https://github.com/acme/charts@v1.3.0#sha256:9f2c…
```

1. **The manifest**: `name`, `version` (semantic: it names the tag),
   `description`, `license`. A version already tagged is an error: what
   a tag names never changes.
2. **The package**: it compiles for every target, has no path
   dependencies, its tests pass, every `pub` declaration (and the
   package) has its `///` comment, and a platform package's generated
   glue is current. It says whether the package is pure or a platform
   package, and why. These are `asuka pkg check`'s.
3. **The repository**: the working tree is clean, so the tag names what
   was checked, and the tag isn't there yet, here or on the remote.
4. **Tags** `v<version>` on the commit (`<dir>/v<version>` for a package
   in a directory of a repository with several), pushes the tag, and
   prints the line to add it with: the hash of the files the tag names
   (`git archive`'s, as a fetch sees them, not what git ignores in the
   working tree).

No archive, no upload, no release to make.

## Commands

| Command | What it does |
|---|---|
| `asuka pkg new charts` | A package: `asuka.toml` (name, version 0.1.0), a file with a function and its test. |
| `asuka pkg check` | The checks `publish` makes; says whether the package is pure or a platform package, and why. |
| `asuka pkg publish` | Checks, tags the version, pushes the tag, prints the line to add it with. |
| `asuka platform generate` | The glue between a platform package's platform declarations and its targets' code (Swift, Kotlin, JavaScript, C), made or updated from its Asuka; the targets' projects made the first time. |
| `asuka platform add <target>` | A target's project for a platform package that has others (`add web`, `add ios`: the Swift package's), with a stub of what it declares; the projects there are left as they are. |
| `asuka add <repo>[@version][/dir]` | Fetches the package (its latest tag without a version; `@latest/dir` for a directory's), hashes its files, adds the line under its `name`, and says whether it's a platform package. A line with a hash is checked against it; a directory (`../colors`) is added as one. |
| `asuka remove charts` | Removes the dependency. |
| `asuka update [charts]` | Lists newer tags of the dependencies' repositories, and what changes in their kinds; `--yes` writes the latest. (`asuka update keygen` stays the key that signs desktop updates.) |
| `asuka fetch` | Fetches every dependency into the cache ahead of a build (CI); the other commands fetch what they need as they go. |
| `asuka cache clean` | Empties the build cache, fetched packages included. |

`asuka new` makes apps and programs (`--bin`), as today; a package is
`asuka pkg new`.

## Not doing

- **Forbidding platform code in packages**: the kind is said, not
  enforced; an app decides what it depends on, knowing what each is.
- **Roc's platform declaration** (an app's entry contract,
  `requires`/`exposes`): the app and the program are the two entry kinds
  Asuka needs.
- **Effect markers** (`!`), **std capability interfaces**: a function
  parameter carries an effect well enough.
- **Two versions of a package at once**: one per name; a conflict is the
  app's one line to fix.
- **Prebuilt packages**: packages are source. A pure one compiles
  quickly, and prebuilt bytecode would tie it to one compiler and lose
  what compiling the whole program does (`@target` folding, inlining,
  values made at build time). A platform package's Swift, Kotlin and C
  are built once per computer by the build cache; binaries in its files
  would be what a reader can't audit. A vendor's closed SDK, with no
  source, stays `[c.prebuilt]`, pinned by the files' hash.

## Changing over

Asuka is experimental (README.md): all of it replaces what's there at
once, with no deprecated spellings or migration. The repository's own
packages, examples, tests and docs (in every language) change in the
same commits: `native` to `platform` (508 declarations), `@platform` to
`@target` (17), `--platform` to `--target`, `asuka native` to `asuka
platform`, `asuka new --lib` to `asuka pkg new`, docs/native.md to
"Platform packages", std's I/O to `platform/` (with docs/stdlib.md and
the website's /docs/std and /docs/platform), and `asuka.lock` and the
registry client removed.
