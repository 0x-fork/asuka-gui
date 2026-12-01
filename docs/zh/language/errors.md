# 错误

可能失败的函数要标注 `throws`，调用它时需要 `try`：

```asuka
enum MailError: Error { offline, server(code: int) }

async fn send(m: Message) throws {
  if !network.online { throw MailError.offline }
  …
}

on press {
  do {
    try await send(draft)
    dismiss()
  } catch MailError.offline {
    showOffline = true
  } catch e {
    alert("Couldn't send", message: e.message)
  }
}

let n = try? parse(text)   // 抛出错误时为 none
```

在表达式后面写 `catch`，可以给它一个备用值：正常时得到表达式的值；表达式里有地方抛出错误时，得到 `catch` 代码块的值（和 `if` 一样，是它的最后一个表达式），除非这个代码块直接离开：

```asuka
let port = try parsePort(text) catch e {
  log(e.message)
  80
}
let size = try await fileSize(path) catch { return }
try save(draft) catch { failed = true }   // 作为语句：不需要提供值
```

它的子句和 `do` 的一样：`catch`、`catch e`、`catch e: ParseError`、`catch MailError.server(code)`，可以连写多个，由第一个接住错误的子句处理。没有子句接住的错误会继续往外抛，所以所在的函数必须标注 `throws`，这和 `try` 的规则相同。如果子句能接住所有错误，整个表达式就不会抛出错误，因此可以用在 `try` 不能出现的地方：组件的 `let` 里（`let port = try parsePort(text) catch { 80 }`，会随着 `text` 的变化保持更新），或者不允许抛出错误的闭包里。它也可以配合 `try await` 使用，以及配合作为值的 `throw`：`let user = cache[id] ?? throw MailError.missing(id)`。

错误的 `message` 是它的 `message` 字段、它的 `fn message() -> string`，或者这个错误按语言的写法写出的样子：类型名、成员名和负载，其中每个值的写法都和插值时写其他值内部的部分一样（`CountError.tooMany(limit: 2)`、`ParseError(line: 3, text: "x")`、`MailError.offline`），与调试器显示的一致，也像调试器那样截短过长的部分（超过 200 字节、字符串超过 120 字节、列表超过 10 项、嵌套超过 3 层的部分写成 `…`）。消息在读取时才生成。`Error("…")` 用一条消息创建一个错误。`catch` 永远不会捕获 task 的取消：取消会一直走到 task 的结尾，并在途中执行各个 `defer`。

`Error` 也可以像 `catch` 那样按错误类型的成员来匹配：`match e { MailError.offline => …; MailError.status(code) => …; _ => e.message }`（`Error` 可能是任何错误，所以匹配要以 `_` 结尾）。

处理函数或 task 没有捕获的错误，会交给包住这个组件的最近的 `Boundary`；如果没有，就交给应用自己的处理（开发时显示出来，发布版本中记录到日志）：

```asuka
Boundary {
  Feed()
  on error(e) { Text("Something went wrong: {e.message}") }
}
```

## 函数会抛出哪些错误

编译器会推断每个函数可能抛出哪些错误：它自己抛出的，加上它用 `try` 调用的函数抛出的，再减去它的 catch 接住的。如果一串 `catch` 把这些错误全部接住，它就接住了一切：外面的函数不需要 `throws`，这样的 catch 表达式也能用在 `try` 用不了的地方，就像带 `catch e` 的那样：

```asuka check
enum MailError: Error {
  offline
  server(code: int)
}

fn send(online: bool) throws -> int {
  if !online { throw MailError.offline }
  throw MailError.server(code: 503)
}

fn status(online: bool) -> string {   // 不需要 throws：send 抛出的每种错误都被接住了
  do {
    return "sent {try send(online: online)}"
  } catch MailError.offline {
    return "offline"
  } catch MailError.server(code) {
    return "the server said {code}"
  }
}

fn describe(online: bool) -> string {
  do {
    return "{try send(online: online)}"
  } catch e {
    return match e {                    // 不需要 _：各个分支接住了 send 抛出的错误
      MailError.offline => "offline"
      MailError.server(code) => "{code}"
    }
  }
}
```

漏掉一种错误的 catch 和以前一样：函数必须标记 throws，编译器会指出漏过去的是什么（`ParseError gets past them`）。用 `Error("…")` 创建的错误、闭包或接口方法抛出的错误、平台包自己的代码抛出的错误，都可能是任何错误：只有接住一切的 catch 才能接住它们。故障（溢出、下标越界）也不属于任何集合：它会穿过没有接住一切的 catch 链，没有 `_` 的 `match` 也会把它继续抛出，直到最近的接住一切的 catch 或 `Boundary`。

`throws(MailError, ParseError)` 写明错误集合，适合调用方需要依赖它的函数（包里 `pub` 的函数）：函数体只能抛出这些错误（编译器会指出它发现的其他错误：[undeclared-error](../errors/undeclared-error.md)），调用方看到的也始终是这些，不管函数体以后会抛出什么。不写括号时，集合就是函数体抛出的那些。无论哪种写法，`asuka doc` 和编辑器的悬停提示都会显示它：`fn readDir(path: string) throws(FsError) -> [Entry]`。

```asuka check
enum MailError: Error {
  offline
}

struct ParseError: Error {
  line: int
}

pub fn send(text: string) throws(MailError, ParseError) {
  if text.isEmpty() { throw ParseError(line: 1) }
  throw MailError.offline
}
```
