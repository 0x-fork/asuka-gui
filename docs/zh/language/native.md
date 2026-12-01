# 平台代码

只有目标平台自己的代码才能做的事，放在平台包里：用 Asuka 声明，再用各目标平台自己的语言实现：

```asuka
pub platform interface Haptics {
  fn impact(style: Feedback)
}

pub platform component MapView(region: Region) {
  prop pins: [Pin] = []
  event regionChanged(region: Region)
}
```

创建模块和调用它都可能失败（某个目标平台可能没有它的代码），所以两者都要加 `try`：`let h = try Haptics()`、`try h.impact(.light)`。`asuka platform generate` 会生成连接各目标平台所实现的 Swift、Kotlin、JavaScript 和 C 代码的胶水代码。详见[平台包](../native.md)。

`platform` 只有在 `fn`、`async`、`interface`、`component` 或 `(` 之前才是关键字；在别处它是普通的名字，`import platform/camera` 也和其他 import 一样。

C 则可以直接调用。`extern` 声明用 C 的类型写明一个 C 函数接收什么、返回什么，Asuka 把每个声明都当作自己的函数来看待（`Int32` 就是 `int`，`CString` 就是 `string`）：

```asuka check
extern type Db with release db_close
extern fn db_open(path: CString) -> Db?
extern fn db_close(db: Db)
extern fn db_each(db: Db, sql: CString, row: fn(CString?) -> bool) -> Int32

extern struct Point {
  x: Float32
  y: Float32
}
```

`extern type` 是 C 给出的一个指针，最后一个引用消失时由它的 release 函数释放；`extern struct` 按值传递；传给 C 的函数就是回调。`asuka.toml` 的 `[c]` 写明应用要编译和链接哪些 C 代码。详见[在 Asuka 中调用 C](../c.md)。

声明了其中任何一种（`platform interface` 或 `platform component`、`extern` 声明、`[c]`），或者导入了这样的包的包，就是平台包；其余的包都是纯包（[包](../packages.md#纯包与平台包)）。
