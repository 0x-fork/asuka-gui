# constant-throws

A value made at build time throws.

An error the compiler reports: the program doesn't build until it's fixed.

## Why

A file's `let` computed from nothing the app changes as it runs (no state, no files, no clock, no network) is made when the program is built, and the app starts with it made. It would throw the same way every time the app started, so the build says so, where it's written.

## How to fix

Fix the value (a pattern, a format, a number in text), or handle the failure where the value is made: `try?` with a fallback (`??`).

## Wrong

```asuka
import std/regex

let word = regex.must("[a-z")

fn isWord(s: string) -> bool = word.matches(s)
```

## Right

```asuka
import std/regex

let word = regex.must("[a-z]+")

fn isWord(s: string) -> bool = word.matches(s)
```
