# 翻译说明

`docs/zh` 是 `docs` 的简体中文版，网站上发布在 `/zh/docs`。本页写给翻译和维护中文文档的人，不会发布到网站。英文页面改动时，同步更新对应的中文页面，标题保持一一对应。

## 原则

**写给中文读者，而不是逐句转写英文。** 英文原文的句式很有特点：大量逗号串联、"the X of Y"、省略主语、名词化。照搬这种结构写出来的中文读起来像机翻。翻译时先读懂一整段在说什么，再用一位熟悉移动开发和桌面、Web 开发的中文工程师会写的方式重新写出来。可以拆句、合句、调整语序、补上主语或连接词（“因此”“也就是说”“不过”），也可以删掉中文里显得多余的指代。不要增删事实，不要漏掉任何细节、限制条件或例外。

参考的语感：Vue、React（react.dev/zh-hans）、MDN 中文版这类社区维护得好的中文技术文档。语气平实、准确、口语化但不随意；称读者为“你”；不用“您”；不用网络流行语。

## 格式

- **结构一一对应**：标题的数量、层级、顺序必须与英文版完全一致（`#`、`##`、`###` ……一个不多一个不少）。网站和链接锚点依赖这一点。标题本身要译成自然的中文。
- 代码块里的代码保持原样；代码里的**注释**译成中文（命令行注释 `# ...`，Asuka、C、Swift、Kotlin 的 `// ...` 都译），但字符串字面量、标识符、命令、路径、参数不动。
- 行内代码（`` `sqlite.open` ``）、API 名、类型名、文件名、命令、环境变量保持英文。
- 链接：文档页之间的链接指向中文页面，锚点用中文标题生成的锚点（GitHub 的规则：小写，去掉标点，空格换成 `-`，如 `parity.md#数据与服务`）。指向仓库其他文件的链接相对于 `docs/zh/`，比英文版多一层 `../`（`../../examples/gallery`）；只有英文版的页面用 `../`（`../device-checklist.md`）。外部链接保持原样。
- `<!-- repository-only:start -->` / `<!-- repository-only:end -->` 这类 HTML 注释原样保留，其中的内容照样翻译。
- 表格保持列数不变，单元格内容翻译。
- 中英文之间、中文与数字之间加一个空格（“在 iOS 16 上”，"用 `asuka dev` 运行"）；行内代码两侧与中文之间也加空格。
- 使用全角中文标点（，。：；？！""（））；但括号内全是英文/代码时可用半角括号加空格。列表项末尾按中文习惯用句号或不用标点，同一列表保持一致。
- 每行不必硬折行；一个段落写成一行即可（英文原文的 72 列折行不需要保留）。
- 粗体、斜体、引用块照原文位置保留。

## 术语表

| 英文 | 中文 | 说明 |
| --- | --- | --- |
| widget | 控件 | "the platform's own widgets" → “平台原生控件” |
| native | 原生 | |
| standard library | 标准库 | `std/...` 的包 |
| platform SDK | 平台 SDK | `platform/...` 的包 |
| component | 组件 | |
| view | 视图 | |
| host | 宿主 | 首次出现可写“宿主（host）” |
| core | 核心 | Asuka 的核心 |
| signal | signal | 保留英文，不译；标题里单独出现时首字母大写（`## Signal`）。操作系统和 GTK 的 signal（崩溃时收到的信号、GTK 信号）不是这个概念，照常译作“信号” |
| effect | effect | 保留英文，如“一个 effect” |
| store (Asuka language) | store | Asuka 语言里的 `store`，保留英文；应用商店的 store 见下文 |
| task (Asuka language) | task | Asuka 语言里的 `task`，保留英文 |
| worker (Asuka language) | worker | Asuka 语言里的 `worker`，保留英文；Web Worker 照常写作 Web Worker |
| state | 状态 | |
| handler | 处理函数 / 事件处理函数 | |
| binding | 绑定 | two-way binding → 双向绑定 |
| slot | 插槽 | |
| owner | owner | 保留英文；首次出现可解释为“所有者” |
| accessor | 访问器 | |
| props | 属性 / props | 元素的键（`width:`、`placeholder:`）译“属性”；与 React 等框架的 props 对照时保留英文 |
| style | 样式 | |
| layout | 布局 | |
| flexbox, grid | flexbox、grid | 保留英文 |
| safe area | 安全区域 | |
| screen | 屏幕 / 页面 | 导航栈里的 screen 译“页面” |
| stack (navigation) | 导航栈 | |
| tab | 标签页 | tab bar → 标签栏 |
| sheet | 弹出面板（sheet） | iOS 的 sheet，可首次注明 |
| alert | 警告框 | |
| menu bar | 菜单栏 | |
| toolbar | 工具栏 | |
| main thread | 主线程 | |
| batch | 批次 / 一批 | |
| flush | 刷新（flush） | |
| op | 操作（op） | ops 指协议里的操作时可保留 ops |
| hot reload / reload on save | 热重载 / 保存即重载 | |
| simulator | iOS 模拟器 | 指 Xcode 的 Simulator |
| emulator | Android 模拟器 | 指 Android Emulator；两者都叫模拟器，需要时加平台名区分 |
| player (app) | 开发 App / 热重载模式 | Asuka 的 player，开发时装在设备上的那个 App。不要译成“播放器”（那是媒体播放器）；说在 player 里运行时译“热重载模式下”，说这个 App 本身（安装、签名、连接、权限）时译“开发 App” |
| release build | 发布构建 | |
| sign / signed | 签名 | |
| notarize | 公证 | |
| bundle ID / application ID | bundle ID / application ID | 保留英文 |
| platform package | 平台包 | 调用平台代码的包（声明 `platform interface`、`platform component`、`extern` 或 `[c]`，或导入这样的包）；`platform interface` 等声明里的 platform 不译 |
| pure package | 纯包 | 不调用平台代码的包；形容词用“纯的”（“这个包是纯的”） |
| target | 目标平台 | `--target ios`、`@target`：构建或运行所针对的系统（iOS、Android、macOS……）；行文中指 `ios-arm64` 这类构建目标时可简称“目标” |
| plugin | 插件 | |
| accessibility | 无障碍 | screen reader → 屏幕阅读器 |
| locale | 区域设置 / 语言区域 | |
| right-to-left | 从右到左 | |
| animation | 动画 | spring → 弹簧动画；transition → 过渡；shared element → 共享元素 |
| gesture | 手势 | |
| haptics | 触感反馈 | |
| tray icon | 托盘图标 | |
| Dock | 程序坞（Dock） | |
| notification | 通知 | push → 推送 |
| store (App Store / Google Play) | 应用商店 | |
| the web | Web | "on the web" → “在 Web 上” / “在浏览器中” |
| the desktop | 桌面端 | |
| phone | 手机 | |
| Mac / PC | Mac / PC | 保留 |
| app | 应用 / App | 一般用“应用”；“the player app”等可用 App |
| table (TOML) | 表 | `asuka.toml` 中的 `[ios]` 等。array of tables（`[[widgets]]`）→ 表数组，inline table → 内联表，与 TOML 中文版规范的用语一致 |

产品名、框架名（UIKit、AppKit、Material 3、GTK、libadwaita、WebView2、SwiftUI、Expo、React Native ……）一律保留英文。

## 示例

> Asuka makes apps in its own language with each platform's own widgets, on iOS, Android, macOS, Windows, Linux and the web.

不好：Asuka 用它自己的语言制作带有每个平台自己的控件的应用，在 iOS、Android、macOS、Windows、Linux 和 web 上。

好：用 Asuka 自己的语言编写应用，就能在 iOS、Android、macOS、Windows、Linux 和 Web 上以各平台的原生控件呈现。

> Save an .asuka file and the app reloads in a moment, the values of its state kept.

不好：保存一个 .asuka 文件，应用在一会儿内重新加载，它的状态的值被保留。

好：保存 .asuka 文件后，应用片刻间就会重新加载，状态里的值都会保留下来。
