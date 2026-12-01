# 包

包用来在应用之间共享 Asuka 代码：组件、store、函数、平台包（连同它们的 Swift、Kotlin、JavaScript 和 C 代码）以及 C 代码（源码，或者厂商预编译好的库）。一个包就是某个版本的 git 仓库：没有需要注册的 registry，也没有什么需要上传。发布一个包，就是推送一个 tag。

## 纯包与平台包

包分为两种，命令行工具会根据包里的内容判断它属于哪一种：

- **平台包**会调用平台代码。它要么自己声明了平台代码（`platform fn`、`platform interface`、`platform component`、`extern` 声明，或者 `asuka.toml` 的 `[c]` 里有自己的 C 代码），要么导入了这样的包：某个 `platform/...` 包，或者某个本身是平台包的依赖，不管隔了多少层。
- 其余的包都是**纯包**。它只做计算、定义类型、构建界面，不触及程序之外的任何东西：不碰文件，不连网络，不读时钟，也不访问设备。

界面不算平台代码：组件、状态、task 和各种元素（`Text`、`Column`、`Button` ……）都属于语言本身，每个目标平台都会把它们画出来，所以一个图表包是纯的。而声明了自己的视图的包（比如 `platform component MapView`，由每个目标平台各自的代码来画）是平台包。

`asuka.toml` 里不会写明一个包属于哪一种。`asuka add` 在添加包时会告诉你，并说明原因（“it imports platform/http”“it declares platform component MapView”）；新版本改变了包的种类时，`asuka update` 会告诉你；`asuka doc`、`asuka pkg check` 以及编辑器里悬停在 import 上时也会显示。不管是谁写的，纯包都没法读取你的文件，也没法把它看到的内容发出去；平台包可以，所以它会被明确标出来。

一个包要保持纯，就让调用方把它需要的外部能力以函数或值的形式传进来，而不是自己去导入：

```asuka
// charts：纯包。用什么去获取数据，由调用方传进来。
pub fn load(url: string, get: async fn(string) throws -> bytes) async throws -> Series { … }
```

```asuka
// 应用把副作用交给它。
import platform/http
import charts

async fn get(url: string) throws -> bytes = (try await http.get(url)).body

component Sales {
  let series = load charts.load("https://…", get: get)
  charts.LineChart(series.value ?? .empty)
}
```

这样它的测试只需传入假的实现，它也能在每个目标平台上运行。

## 使用包

```sh
asuka add https://github.com/acme/charts           # 最新版本
asuka add https://github.com/acme/charts@v1.2.0    # 指定版本
asuka add https://github.com/acme/mono@latest/icons  # 仓库某个目录里的包
asuka add ../colors                                # 项目旁边的一个目录
asuka remove charts
```

`asuka add` 会下载这个包，计算它的文件的哈希，以包名为键把一行依赖写进 `asuka.toml`，并告诉你它是哪种包：

```text
$ asuka add https://github.com/acme/maps
added    maps = "https://github.com/acme/maps@v2.1.0#sha256:41ab…"
         a platform package: declares platform component MapView (maps.asuka:12)
```

```toml
[dependencies]
charts = "https://github.com/acme/charts@v1.3.0#sha256:9f2c…"
maps = "https://github.com/acme/maps@v2.1.0#sha256:41ab…"
```

然后按名字导入它：

```asuka
import charts

charts.LineChart(points) { height: 200 }
```

`asuka dev`、`asuka build` 和 `asuka test` 第一次运行时会下载 `asuka.toml` 中列出的包，之后就一直使用下载好的副本。`asuka fetch` 会提前下载全部依赖（适合 CI）。

### 依赖的写法

| 在 asuka.toml 中 | 含义 |
|---|---|
| `charts = "https://github.com/acme/charts@v1.3.0#sha256:…"` | 某个 tag 上的仓库，附带其文件的哈希 |
| `icons = "https://github.com/acme/mono@v2.0.1/icons#sha256:…"` | 仓库某个目录里的包，tag 为 `icons/v2.0.1` |
| `colors = "../colors"` | 项目旁边的一个目录，适合同时开发两者时使用 |

键是包名，一个单词（字母、数字和 `_`），代码就用它来导入。`@` 后面是一个 tag（或者一个提交）。`#` 后面的哈希是对包里所有文件计算的 SHA-256：按排序后的顺序，覆盖每个文件的路径和内容，与 Go 模块哈希的算法相同。因此不管文件是通过什么方式下载的，哈希都一样。如果 tag 被移动过，或者下载的内容变了，哈希就对不上，里面的任何东西都不会被使用。

哈希由 `asuka add` 来写，不需要你手写。它也接受一整行（包括哈希，就像 `asuka pkg publish` 输出的那样），并用这个哈希校验下载到的文件。

目录依赖用于同时开发两个包：已发布的包不能依赖目录。

### 包从哪里来

对于 GitHub、GitLab 和 Codeberg 上的仓库，命令行工具会以 tarball 的形式下载某个 tag（只需一个请求，不需要 git）；其他仓库则用 `git` 获取。私有仓库使用 `~/.netrc` 中的凭据，GitHub 上的私有仓库还可以用 `GITHUB_TOKEN`。

每个包的文件都按哈希保存在构建缓存中，一台电脑只存一份：所有用到这个版本的项目共用它；所有依赖都下载好之后，项目可以离线构建。`asuka cache clean` 会清空缓存，下载的包也一并清掉。下载时不会运行包里的任何东西：包没有安装脚本。

### 选用哪个版本

`asuka.toml` 写的是什么，构建的就是什么：不做任何版本解析，哈希本身就是锁定。所以别人打了新的 tag 不会让你的构建发生变化。

在一个应用中，每个包只有**一个版本**。如果两个包依赖同一个包的同一个版本，它们就共用这一份；如果版本不同，构建会失败，并列出这两个版本以及分别是谁引入的。解决办法是由应用自己在 `asuka.toml` 里写明这个包：构建中的所有包都会用这一个版本。

### 更新

```sh
asuka update                  # 每个依赖较新的 tag
asuka update charts --yes     # 写入 charts 的最新版本
```

`asuka update` 会列出各依赖仓库中较新的版本 tag；加上 `--yes` 时，它会写入每个依赖的最新版本（下载并计算哈希），并在某个包的种类发生变化时告诉你（一个纯包开始导入 `platform/http`，就成了平台包）。这样一个图表库开始使用网络时，就不会等到以后才被意外发现：

```text
charts       v1.2.0 → v1.3.0
             was pure; now a platform package: imports platform/http (load.asuka:3), which …
```

## 编写包

包就是一个包含 `asuka.toml` 和 `.asuka` 文件的目录。`asuka pkg new ./charts` 会创建一个：包括它的 `asuka.toml`、一个带函数及其测试块的文件，以及一份 `AGENTS.md`（`asuka new` 创建的是应用和程序）：

```toml
name = "charts"
version = "1.2.0"
description = "Charts drawn with Asuka's Canvas"
license = "MIT"
repository = "https://github.com/acme/charts"

[dependencies]
colors = "https://github.com/acme/colors@v0.3.0#sha256:…"
```

包里的 `pub` 声明就是应用可以导入的内容。包还可以包含平台代码（[平台包](native.md)）和 C 代码，可以是自己的源码，也可以是厂商预编译好的库（[在 Asuka 中调用 C](c.md)）；包含其中任何一种的包都是平台包。

### 编写文档

包的文档写在源码里。第一个声明上方写一段 `// Package <name> …` 注释，说明这个包是做什么的；每个 `pub` 声明正上方的 `///` 注释说明它的作用，结构体的字段、枚举的分支和方法上方的 `///` 注释则说明它们各是什么。比周围多缩进两个空格的行是示例，会作为 Asuka 代码显示：

```asuka
// Package charts 用 Asuka 的 Canvas 画图表：柱状图、折线图和饼图，
// 数据变化时带动画。
//
//   Bars(data: sales) { color: .blue }

/// 每个值画一根柱子，按最大值缩放。
pub component Bars(data: [float]) {
  …
}
```

`asuka doc` 把包的文档输出为 Markdown：先是包的注释，以及它是纯包还是平台包，然后是每个 `pub` 声明的签名和注释，按函数、组件、store 和类型分组。它接受一个导入路径、一个目录，或者什么都不写（当前目录的包），再加一个名字就只输出那一项：

```sh
asuka doc                         # 当前目录的包
asuka doc colors                  # 一个依赖
asuka doc std/time Time.add       # 一个声明
asuka doc ./charts -o API.md      # 写进文件
```

本站上标准库和平台 SDK 的页面也是这样从源码生成的。编辑器在悬停时会显示 `///` 注释（见[编辑器](development.md#编辑器)）。

### 发布

```text
$ cd charts && asuka pkg publish
checked  charts 1.3.0: pure, its tests passed, every pub declaration documented
tagged   v1.3.0 (3f9a2c1), pushed to origin
add it with:
  asuka add https://github.com/acme/charts@v1.3.0#sha256:9f2c…
```

`asuka pkg publish` 先检查这个包，然后用它的版本号给当前提交打上 tag 并推送。不需要打包，不需要上传，也不需要创建 release。`asuka pkg check` 做同样的检查，但不打 tag：

- **清单**：`name`、`version`（语义化版本，它决定 tag 的名字）、`description` 和 `license`。已经打过 tag 的版本会报错：tag 指向的内容永远不变，所以请提升版本号。
- **包本身**：没有目录依赖，能为每个目标平台编译，测试通过，每个 `pub` 声明都有 `///` 注释，平台包生成的代码是最新的。两个命令都会说明它是纯包还是平台包，以及原因。
- **工作区**是干净的（`publish` 才检查），这样 tag 指向的正是检查过的内容。

tag 的名字是 `v<version>`（`v1.3.0`）；如果一个仓库里有多个包，某个目录里的包的 tag 是 `<dir>/v<version>`（`icons/v2.0.1`）。`--remote` 指定推送到哪个 remote（默认是 `origin`）。它最后输出的那一行，就是别人用来添加这个包的命令。

## 标准库与平台 SDK

`std/json`、`std/time` 等标准库，以及 `platform/http`、`platform/camera` 等平台 SDK 的包，都随命令行工具一起提供，版本也跟着命令行工具走：不需要 `asuka add`。标准库是纯的；平台 SDK 则负责访问设备、操作系统和网络。包不能以 `std/` 或 `platform/` 命名（`asuka add` 会拒绝）。每个包的 API 都在参考里：[标准库](std.md)和[平台 SDK](platform.md)（在终端里用 `asuka doc std/time`）。
