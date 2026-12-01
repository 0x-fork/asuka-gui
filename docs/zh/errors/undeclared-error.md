# undeclared-error

函数抛出了它的 throws(…) 没有列出的错误。

编译器报告的错误：修正之前程序无法构建。

## 原因

函数的 `throws(MailError)` 告诉调用方需要处理哪些错误：接住这些错误的 catch 就接住了一切。函数体抛出的其他错误，会到达那些以为它不可能出现的调用方。

## 如何修正

把它写进 `throws(…)`，在函数里接住它，或者去掉括号（只写 `throws`），让错误集合就是函数体抛出的那些。

## 错误示例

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

## 正确示例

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
