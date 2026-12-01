# constant-throws

在构建时生成的值抛出了错误。

编译器报告的错误：修正之前程序无法构建。

## 原因

文件级的 `let` 如果只由应用运行时不会改变的东西计算出来（不读状态、文件、时钟或网络），就会在构建程序时生成，应用启动时它已经是现成的值。它每次启动都会以同样的方式抛出错误，所以构建会在它写出的地方直接报告。

## 如何修正

改正这个值（模式、格式、文本里的数字），或者在生成值的地方处理失败：用 `try?` 加上后备值（`??`）。

## 错误示例

```asuka
import std/regex

let word = regex.must("[a-z")

fn isWord(s: string) -> bool = word.matches(s)
```

## 正确示例

```asuka
import std/regex

let word = regex.must("[a-z]+")

fn isWord(s: string) -> bool = word.matches(s)
```
