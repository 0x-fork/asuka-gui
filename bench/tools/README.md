# Toolchain benchmarks

```sh
go test ./bench/tools -bench . -benchmem          # asuka check's compile, in process, on the biggest packages
bench/tools/instr.sh 5 ./asuka-old ./asuka-new    # whole commands, instructions retired (median of 5)
go run ./bench/tools/matrix -cli ./asuka -runs 5  # check and test in four states, as Roc measures its builds
ASUKA_CPUPROFILE=cpu.out asuka check std/base     # a command's CPU profile (ASUKA_MEMPROFILE: allocations)
go tool pprof -top asuka cpu.out
```

## Before and after the performance pass

Instructions retired by the whole command (median of 5, Apple M5;
`instr.sh`), the CLI before the pass and after:

| command | before | after | |
|---|---:|---:|---:|
| asuka version | 179M | 58M | 3.1× |
| asuka check examples/counter | 230M | 80M | 2.9× |
| asuka check std/base | 460M | 235M | 2.0× |
| asuka check std/template | 358M | 164M | 2.2× |
| asuka check examples/usage | 547M | 263M | 2.1× |
| asuka check examples/gallery | 469M | 239M | 2.0× |
| asuka fmt -l std/base | 231M | 106M | 2.2× |
| asuka test examples/counter | 1,000M | 138M | 7.2× |

`asuka test examples/counter` went from 85 ms to 45 ms of wall time
and from 0.28 s to 0.02 s of system time.

What each change bought:

- **Startup** (lang/diag): too-large's example program, 70,000 lines,
  was written with fmt.Fprintf as the package initialized, in every
  command: 9.6 MB, 140,000 allocations, ~10 ms. It's made when read.
- **Garbage collection** (cmd/asuka): a one-shot command's heap is tens
  of megabytes and collecting it as it went cost a third of a check;
  those commands collect only past 1 GiB (dev and lsp keep the
  default).
- **The object cache** (internal/cbuild): an unchanged build re-read
  and re-hashed ~600 core files, stat'ed each header once per object,
  read 300 manifests and rewrote 600 modification times. File hashes
  are kept across processes by size and modification time, a build
  hashes each file once, a set of a build's objects is found in one
  file, and entries are marked used hourly.
- **Compiling for every platform** (lang/compile): a program with
  platforms' files compiles them at once, sharing the files read;
  naming a std package's directory stats one file instead of globbing
  them all. The language server checks the other platforms at once.

In process (`go test ./bench/tools -bench Check`), a check of std/base
for every platform is about 25 ms and the counter's 5 ms; what remains
is parsing, checking and lowering, with the prelude parsed and checked
again by each compile.

## Build times, as Roc measures them

Roc 0.1.0's release (rtfeldman.com/roc-0.1.0) measured its commands in
four states; `go run ./bench/tools/matrix` measures asuka's the same
way (rfcs/0018), each the median of 3 runs of the whole command on a
copy of the app, as instructions retired and wall time (Apple M5):

- **cold**: a fresh `ASUKA_CACHE`, nothing built: a check of an app
  whose lets are made at build time builds the VM runner (the core, in
  C) first, once per computer; a test builds it too.
- **warm**: run once before, nothing changed.
- **root changed**: a function added to the app's root file.
- **import changed**: a function added to a package the root imports
  (examples/notes' model).

| app | command | cold | warm | root changed | import changed |
|---|---|---:|---:|---:|---:|
| examples/counter | asuka check | 1756M, 108 ms | 145M, 15 ms | 145M, 16 ms | — |
| examples/counter | asuka test | 5936M, 5.95 s | 265M, 37 ms | 265M, 37 ms | — |
| examples/notes | asuka check | 1936M, 122 ms | 333M, 27 ms | 333M, 27 ms | 332M, 27 ms |
| examples/notes | asuka test | 7301M, 16.32 s | 851M, 162 ms | 851M, 165 ms | 853M, 164 ms |
| examples/hackernews | asuka check | 6221M, 6.76 s | 704M, 97 ms | 701M, 84 ms | — |
| examples/hackernews | asuka test | 9638M, 13.96 s | 893M, 132 ms | 889M, 142 ms | — |
| examples/usage | asuka check | 6570M, 13.42 s | 983M, 104 ms | 984M, 93 ms | — |
| examples/usage | asuka test | 10008M, 17.37 s | 1221M, 105 ms | 1223M, 116 ms | — |

A change that doesn't change what a test runs leaves its result kept
(testing.md, Results kept), so root and import changes cost what a
check does, plus compiling the tests and hashing what each reaches.
