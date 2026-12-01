# undeclared-error

関数が throws(…) に書かれていないエラーを投げる。

コンパイラーが報告するエラーです。直すまでプログラムはビルドできません。

## 理由

関数の `throws(MailError)` は、呼び出し側が扱うべきエラーを示します。それらを受け取る catch はすべてを受け取ったことになります。本体がそれ以外のエラーを投げると、起こらないと伝えられた呼び出し側に届いてしまいます。

## 直し方

`throws(…)` に書き加えるか、関数の中で受け取るか、括弧を外して（`throws` だけにして）本体が投げるエラーをそのまま集合にします。

## 誤った例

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

## 正しい例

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
