# undeclared-error

A function throws an error its throws(…) doesn't name.

An error the compiler reports: the program doesn't build until it's fixed.

## Why

A function's `throws(MailError)` says which errors its callers have to handle: a catch chain that takes those takes everything. An error its body throws beyond them would reach callers that were told it can't.

## How to fix

Name it in `throws(…)`, catch it in the function, or leave the parentheses out (`throws`), so the set is what the body throws.

## Wrong

```asuka
enum MailError: Error {
  offline
}

struct ParseError: Error {
  line: int
}

fn send(online: bool, text: string) throws(MailError) {
  if !online { throw MailError.offline }
  if text.isEmpty() { throw ParseError(line: 1) }
}
```

## Right

```asuka
enum MailError: Error {
  offline
}

struct ParseError: Error {
  line: int
}

fn send(online: bool, text: string) throws(MailError, ParseError) {
  if !online { throw MailError.offline }
  if text.isEmpty() { throw ParseError(line: 1) }
}
```
