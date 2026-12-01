# constant-throws

ビルド時に作られる値がエラーを投げる。

コンパイラーが報告するエラーです。直すまでプログラムはビルドできません。

## 理由

アプリの実行中に変わるもの（状態、ファイル、時計、ネットワーク）を何も読まずに計算されるファイルの `let` は、プログラムのビルド時に作られ、アプリは作られた値を持って起動します。起動のたびに同じようにエラーを投げるはずなので、ビルドがそれを書かれた場所で知らせます。

## 直し方

値を直します（パターン、書式、テキストの中の数）。あるいは値を作る場所で失敗を扱います。`try?` と代わりの値（`??`）を使います。

## 誤った例

```asuka
import std/regex

let word = regex.must("[a-z")

fn isWord(s: string) -> bool = word.matches(s)
```

## 正しい例

```asuka
import std/regex

let word = regex.must("[a-z]+")

fn isWord(s: string) -> bool = word.matches(s)
```
