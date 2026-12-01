# invalid-flag-spec

`flag.parse`（と `os.flags`）がコマンドラインを読み込めない型。

コンパイラーが報告するエラーです。直すまでプログラムはビルドできません。

## 理由

std/flag は struct のフィールドからコマンドラインを読みます。既定値のあるフィールドはオプション、ないフィールドは引数で、`bool` はスイッチなので既定値が必要です。

## 直し方

スイッチには既定値を付け（`verbose: bool = false`）、オプションはメッセージが挙げる型にします。

## 誤った例

```asuka
import platform/os

struct Options {
  verbose: bool
}

fn main() {
  let o = os.flags<Options>()
  print(o.verbose)
}
```

## 正しい例

```asuka
import platform/os

struct Options {
  verbose: bool = false
}

fn main() {
  let o = os.flags<Options>()
  print(o.verbose)
}
```
