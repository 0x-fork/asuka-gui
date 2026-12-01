# Packages

Packages share Asuka code between apps: components, stores, functions,
platform packages (with their Swift, Kotlin, JavaScript and C), and C
(its sources, or a vendor's prebuilt libraries). A package is a git
repository at a version: there's no registry to sign up to and nothing
to upload. Publishing a package is pushing a tag.

## Pure packages and platform packages

A package is one of two kinds, and the CLI tells which from what's in
it:

- A **platform package** calls platform code. It declares some (a
  `platform fn`, a `platform interface`, a `platform component`, an
  `extern` declaration, C of its own in `asuka.toml`'s `[c]`), or it
  imports a package that does: a `platform/...` package, or a
  dependency that's a platform package, however deep.
- Every other package is **pure**. It computes, defines types and
  builds UI, and reaches nothing outside the program: no files, no
  network, no clock, no device.

UI isn't platform code: components, state, tasks and the elements
(`Text`, `Column`, `Button`...) are the language's, and every target
draws them, so a chart package is pure. A package that declares a view
of its own (a `platform component MapView`, drawn by each target's
code) is a platform package.

Nothing in `asuka.toml` says which a package is. `asuka add` says it
when it adds one, and why ("it imports platform/http", "it declares
platform component MapView"), `asuka update` says it when a new version
changes it, and `asuka doc`, `asuka pkg check` and the editor's hover
on an import say it too. A pure package can't read your files or post
what it's shown, whoever wrote it; a platform package can, and is named
as one.

A package stays pure by taking what it needs of the world from its
caller, as a function or a value, instead of importing it:

```asuka
// charts: pure. What it fetches with, it's given.
pub fn load(url: string, get: async fn(string) throws -> bytes) async throws -> Series { … }
```

```asuka
// The app hands it the effect.
import platform/http
import charts

async fn get(url: string) throws -> bytes = (try await http.get(url)).body

component Sales {
  let series = load charts.load("https://…", get: get)
  charts.LineChart(series.value ?? .empty)
}
```

Its tests then pass fakes, and it runs on every target.

## Using a package

```sh
asuka add https://github.com/acme/charts           # its latest version
asuka add https://github.com/acme/charts@v1.2.0    # a version
asuka add https://github.com/acme/mono@latest/icons  # a package in a directory of a repository
asuka add ../colors                                # a directory beside the project
asuka remove charts
```

`asuka add` fetches the package, hashes its files, writes its line in
`asuka.toml` under its name, and says what it is:

```text
$ asuka add https://github.com/acme/maps
added    maps = "https://github.com/acme/maps@v2.1.0#sha256:41ab…"
         a platform package: declares platform component MapView (maps.asuka:12)
```

```toml
[dependencies]
charts = "https://github.com/acme/charts@v1.3.0#sha256:9f2c…"
maps = "https://github.com/acme/maps@v2.1.0#sha256:41ab…"
```

Then import it by its name:

```asuka
import charts

charts.LineChart(points) { height: 200 }
```

`asuka dev`, `asuka build` and `asuka test` fetch what `asuka.toml`
names, the first time, and use it from then on. `asuka fetch` fetches
everything ahead of time (CI).

### A dependency's line

| In asuka.toml | What it is |
|---|---|
| `charts = "https://github.com/acme/charts@v1.3.0#sha256:…"` | a repository at a tag, with its files' hash |
| `icons = "https://github.com/acme/mono@v2.0.1/icons#sha256:…"` | a package in a directory of a repository, tagged `icons/v2.0.1` |
| `colors = "../colors"` | a directory beside the project, while you work on both |

The key is the package's name, a word (letters, digits and `_`), and
it's what code imports. After `@` comes a tag (or a commit). The hash
after `#` is SHA-256 over the package's files, each one's path and
contents in sorted order, as Go's module hashes are: it's the same
however the files arrive. A tag that moved, or a download that
changed, doesn't match it, and nothing from it is used.

`asuka add` writes the hash; you don't. It also takes a whole line,
hash included (as `asuka pkg publish` prints it), and checks the files
against it.

A directory is for working on two packages at once: a published
package can't name one.

### Where packages come from

The CLI fetches a tag of a GitHub, GitLab or Codeberg repository as
their tarball (one request, no git), and any other repository with
`git`. Private repositories are fetched with the credentials in
`~/.netrc`, and `GITHUB_TOKEN` for GitHub's.

Each package's files are kept in the build cache, by their hash, once
per computer: every project that names that version shares them, and
with everything fetched, a project builds offline. `asuka cache clean`
empties the cache, fetched packages included. Nothing a package
contains runs when it's fetched: there are no install scripts.

### Which versions

What `asuka.toml` names is what's built: nothing is resolved, and the
hashes are the lock, so a build never changes because someone tagged
something.

Each package has **one version** in an app. When two packages name one
package at the same version, they share it; at different versions, the
build fails, naming both and who brings each. The app settles it by
naming that package itself, in its own `asuka.toml`: every package in
the build then gets that one.

### Updates

```sh
asuka update                  # the newer tags of each dependency
asuka update charts --yes     # writes charts' latest
```

`asuka update` lists the newer version tags of the dependencies'
repositories; with `--yes` it writes the latest of each, fetched and
hashed, and says when one changes kind (a pure package that now
imports `platform/http` is a platform package), so a chart library
that starts using the network isn't a surprise found later:

```text
charts       v1.2.0 → v1.3.0
             was pure; now a platform package: imports platform/http (load.asuka:3), which …
```

## Making a package

A package is a directory with an `asuka.toml` and its `.asuka` files.
`asuka pkg new ./charts` makes one: its `asuka.toml`, a file with a
function and its test block, and an `AGENTS.md` (`asuka new` makes
apps and programs):

```toml
name = "charts"
version = "1.2.0"
description = "Charts drawn with Asuka's Canvas"
license = "MIT"
repository = "https://github.com/acme/charts"

[dependencies]
colors = "https://github.com/acme/colors@v0.3.0#sha256:…"
```

Its `pub` declarations are what apps import. A package can hold
platform code too ([Platform packages](native.md)) and C, its own
sources or a vendor's prebuilt libraries ([C from Asuka](c.md)); a
package with either is a platform package.

### Documenting it

A package documents itself in its source. A `// Package <name> …`
comment above its first declaration says what it is; a `///` comment
right above a `pub` declaration says what that one does, and above a
struct's fields, an enum's cases and its methods, what they are. Lines
indented by two spaces more are an example, shown as Asuka:

```asuka
// Package charts draws charts with Asuka's Canvas: bars, lines and
// pies, animated as their data changes.
//
//   Bars(data: sales) { color: .blue }

/// A bar for each value, scaled to the largest.
pub component Bars(data: [float]) {
  …
}
```

`asuka doc` prints a package's documentation as Markdown: the package's
comment, whether it's pure or a platform package, then each `pub`
declaration's signature and comment, grouped as functions, components,
stores and types. It takes an import path, a directory or nothing (the
package here), and a name for just that one:

```sh
asuka doc                         # the package in this directory
asuka doc colors                  # a dependency
asuka doc std/time Time.add       # one declaration
asuka doc ./charts -o API.md      # into a file
```

The standard library's and the platform SDK's pages on this site are
the same, from their source. Editors show the `///` comments on hover
([Editors](development.md#editors)).

### Publishing

```text
$ cd charts && asuka pkg publish
checked  charts 1.3.0: pure, its tests passed, every pub declaration documented
tagged   v1.3.0 (3f9a2c1), pushed to origin
add it with:
  asuka add https://github.com/acme/charts@v1.3.0#sha256:9f2c…
```

`asuka pkg publish` checks the package, then tags the commit with its
version and pushes the tag. There's no archive, no upload and no
release to make. `asuka pkg check` makes the same checks without
tagging:

- **The manifest**: `name`, `version` (semantic: it names the tag),
  `description` and `license`. A version already tagged is an error:
  what a tag names never changes, so raise the version.
- **The package**: no directory dependencies, it compiles for every
  target, its tests pass, every `pub` declaration has its `///`
  comment, and a platform package's generated code is current. Both
  commands say whether it's pure or a platform package, and why.
- **The working tree** is clean (for `publish`), so the tag names what
  was checked.

The tag is `v<version>` (`v1.3.0`); a package in a directory of a
repository that holds several is tagged `<dir>/v<version>`
(`icons/v2.0.1`). `--remote` names the remote to push to (`origin` by
default). The line it prints is what others add.

## The standard library and the platform SDK

`std/json`, `std/time` and the rest of the standard library, and
`platform/http`, `platform/camera` and the rest of the platform SDK,
come with the CLI, versioned with it: they need no `asuka add`. The
standard library is pure; the platform SDK is what reaches the device,
the operating system and the network. A package can't be named under
`std/` or `platform/` (`asuka add` refuses it). Each one's API is in the
reference: the [standard library](std.md)'s and the [platform
SDK](platform.md)'s (`asuka doc std/time` in a terminal).
