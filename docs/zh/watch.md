# Apple Watch 与 Wear OS

Asuka 应用可以运行在 Apple Watch 上，使用的是手表自己的控件，就像在手机上使用手机的控件一样：按钮、开关、滑块、步进器、选择器和列表都是 SwiftUI 的，导航和提醒框也由 watchOS 自己绘制，能滚动的内容用数码表冠来滚动。Asuka 在手表上的布局方式和在其他地方一样，所以为手机写的界面到了手腕上还是同一个界面，只是缩放到合适的大小。

手表上跑的是同一份代码。手表应用由 iOS 应用的代码构建而成，所以在那里 `@target == .iOS`，和 Apple TV 一样，你为 iOS 写的文件和分支都可以照常使用。`environment().watch` 会告诉你应用正运行在手表上，方便你只显示更少、更大的内容。

应用也能运行在 Wear OS 手表上，用的是 Android 应用的代码：见 [Wear OS](#wear-os)。在那一节之前的内容都是关于 Apple Watch 的。

## 运行

```sh
asuka dev --target watchos .                  # 在手表模拟器上运行，保存即重新加载
asuka build --target watchos --simulator .    # 用于模拟器的发布版 .app
asuka build --target watchos .                # 独立手表应用的 .ipa，位于 dist/watchos
asuka publish --target watchos .              # 构建并上传到 App Store Connect，供 TestFlight 使用
```

`asuka dev --target watchos` 会在 Apple Watch 模拟器上运行应用：优先使用已经启动的那台，否则使用最新的 Apple Watch Series 模拟器，没有的话就新建一台并启动它（用 `--device` 可以指定其他模拟器）。保存后应用会重新加载，状态保持不变，和在手机上一样。手表模拟器随 Xcode 的 watchOS 平台一起安装：在 Xcode › Settings › Components 中安装，或者运行 `xcodebuild -downloadPlatform watchOS`。在模拟器里，滚动鼠标滚轮或在触控板上滑动，就相当于转动数码表冠。

`asuka dev` 只能在手表模拟器上运行，不能在真实的手表上运行：watchOS 不允许应用建立重新加载所需的、连到你电脑的连接。要在手表上试用应用，请用发布版构建，通过 TestFlight 安装。

## 构建与发布

`asuka build --target watchos` 会构建一个独立手表应用：它从手表上的 App Store 安装，不需要 iPhone 应用也能运行（watchOS 10 及以上）。它的可执行文件可以在所有装有 watchOS 10 的 Apple Watch 上运行，也就是 Series 4 及之后的机型。`dist/watchos` 中的 `.ipa` 就是 App Store Connect 接受的独立手表应用的格式：手表应用装在一个只负责携带它的小 iPhone 应用里，这个 iPhone 应用永远不会出现在手机上。（如果手表应用由 iPhone 应用携带，它会和 iPhone 应用一起构建：见[与 iPhone 应用一起](#与-iphone-应用一起)。）

签名需要你团队的两个描述文件：一个是手表应用的 watchOS 描述文件，它的 ID 是应用 ID 加上 `.watchkitapp`（例如 `dev.asuka.counter.watchkitapp`）；另一个是应用 ID 本身的 iOS 描述文件，也就是 App Store Connect 中那条记录的 ID。两者都在 developer.apple.com 上创建（Profiles › +），默认使用 App Store 分发，也可以用 `--distribution` 选择。`--profile` 或 `asuka.toml` 中 `[watch]` 的 `profile` 用来指定手表应用的描述文件（[asuka.toml](asuka-toml.md#watch)），`ios.profile` 指定 iPhone 应用的。

`asuka publish --target watchos` 会生成这个构建并上传到 App Store Connect，和 `--target ios` 上传 iPhone 应用一样（[发布到应用商店](shipping.md#发布到应用商店)），选项也相同：`--groups` 把构建交给 TestFlight 的测试组，`--notes` 写明新内容，`--review` 提交 App 审核，`--no-wait` 在上传完成后就结束，`--file` 上传之前构建好的 `.ipa`。独立手表应用在 App Store Connect 中是一条 iOS 应用的记录（像 iPhone 应用一样用应用的 ID 创建）：它的构建、版本和审核都属于这条记录的 iOS 平台，App Store 只在手表上提供它。

应用图标就是 `asuka.toml` 中的 `icon`，手表会把它显示成圆形：重要的内容请放在图标中间。

## 应用代码的更新

在两次 App Store 发布之间，手表应用可以像手机应用一样通过无线方式更新代码（[应用代码的更新](shipping.md#手机应用代码的更新)）：用 `asuka.toml` 中的 `[updates]` 构建，再为手表的构建发布更新。

```sh
asuka build --target watchos --update        # 写入 dist/watchos/updates：签名后的更新及其清单
asuka publish --target watchos --update      # 生成更新，并上传到 [updates] 指定的位置
```

手表的更新是独立的：手表构建的指纹来自手表自己的原生部分（它的宿主，以及为 watchOS 构建的包），手表上的 `platform/update` 读取的是更新源中的 `update-watchos-<指纹>.json`，所以 iPhone 和手表永远不会接收对方的更新。一处改动要发到哪些平台，就为每个平台各发布一次。更新保存在应用的目录（Application Support）中；和手机上一样，如果一个更新连续两次在启动后的最初几秒内结束，应用会回到构建自带的代码。

## 与 iPhone 应用一起

如果一个应用既有 iPhone 应用又有对应的手表应用，就在 `asuka.toml` 中写明：

```toml
[watch]
companion = true
```

这样 `asuka build --target ios` 也会用同一份代码构建手表应用，并把它放进 iPhone 应用的 `Watch` 文件夹：只有一个 `.ipa`、App Store Connect 中只有一条记录，`asuka publish --target ios` 会一并上传两者。安装 iPhone 应用后，配对的手表上会提示安装手表应用；手表应用也能单独从手表的 App Store 安装，iPhone 不在身边时同样可以运行。设备构建会用 `<id>.watchkitapp` 的 watchOS 描述文件（`[watch]` 的 `profile`，或最匹配的那个）为它签名，iPhone 应用则用自己的描述文件；`asuka build --target watchos --simulator` 仍然只为模拟器单独构建手表应用。

两个应用通过 `platform/companion`（Apple 的 WatchConnectivity）互相通信，两边调用的是同样的函数：在 iPhone 上，对方是手表应用；在手表上，对方是 iPhone 应用。

```asuka check
import platform/companion

component Score {
  state score = 0
  state said = ""

  // What the other app sends; a message that waits gets an answer.
  task {
    for await m in companion.messages() {
      said = m.text
      if m.wantsReply { companion.reply(m, text: "{score}") }
    }
  }

  Column {
    Text("Theirs: {companion.context()}")
    Text(said)
    Button("Point") {
      on press {
        score += 1
        // The latest state, for the other app whenever it next runs.
        try? companion.setContext("{score}")
        // A message now, if the other app can answer.
        if companion.reachable() {
          said = (try? await companion.send("point")) ?? ""
        }
      }
    }
  }
}
```

- `companion.status()`（会被追踪）说明对方是否在：`paired`、`installed`，以及 `reachable`，即对方现在能否回复消息。`available()` 和 `reachable()` 是它的简写。
- `send(text)` 给对方发一条消息（对方必须可达），并返回对方的 `reply`。`queue(text)` 把消息留到对方下次运行时送达，即使这个应用已经退出，也会按顺序送到。`messages()` 读取这两种消息，包括在第一次读取之前就已到达的。
- `setContext(text)` 为对方保存这一端的最新状态，对方用 `context()`（会被追踪）读取：只有最新的一份会送到。
- `sendFile(path, metadata:)` 在后台发送文件；`files()` 给出收到的文件，它们已被移到应用的目录里。

消息是文本：要传的内容请用 `std/json` 编码。在没有配对设备的环境里（iPad、Android、桌面端），`available()` 为 false，调用会抛出 `CompanionError.unavailable`；测试中可以用 `companion.fake()` 装一个假的对方。要在模拟器上同时试用两个应用，先把一台手表模拟器和一台 iPhone 模拟器配对（`xcrun simctl pair <手表> <iPhone>`），启动两台，再分别安装两个应用的模拟器构建：iPhone 应用装到 iPhone 上，它的手表应用（在 iPhone 应用的 `Watch` 文件夹里）装到手表上。模拟器之间能传消息和上下文，但传不了 `queue` 的消息和 `sendFile` 的文件：这两项请在真机手表和 iPhone 上试。

## 复杂功能

手表上的小组件就是它的复杂功能：显示在表盘上，也显示在智能叠放中。它们就是 `asuka.toml` 中的 `widgets`，取手表支持的尺寸：`circular`、`rectangular`、`inline`（在 iPhone 上是锁屏的尺寸），以及手表独有的 `corner`：

```toml
[[widgets]]
kind = "steps"
name = "Steps"
description = "Today's steps"
sizes = ["small", "circular", "rectangular", "corner"]
```

手表应用用 `platform/widget` 填充它们，就像 iPhone 应用填充自己的小组件一样：在手表应用的代码里调用 `widget.set("steps", widget.Entry(...))`，内容就会显示在手表的表盘上。`corner` 会显示 `symbol` 和 `value`，或者 `progress` 的仪表，沿着屏幕边缘弯曲排列；应用自己的布局（`layout`、`sizes[.corner]`）在任何尺寸下都能绘制。没有手表尺寸的小组件只属于 iPhone，`corner` 则只属于手表。

CLI 会把手表的小组件扩展（WidgetKit 的，ID 为`<手表应用的 ID>.widgets`）构建进手表应用，并让两者共享一个 App Group。设备构建会用 `<id>.watchkitapp.widgets` 的 watchOS 描述文件（`[watch]` 的 `widgetProfile`，或最匹配的那个）为它签名，两个描述文件都需要开启 App Groups 功能。

## 手表上显示什么

只要 watchOS 有对应的控件，每个元素用的就是手表自己的控件：

| 组件 | 在 Apple Watch 上 |
|---|---|
| `Text`、`RichText` | SwiftUI 的文字，使用手表的系统字体和用户设置的字号；富文本保留样式和链接颜色，但不显示内嵌组件 |
| `Button` | 手表的按钮：圆角胶囊形状，`variant: .filled` 时用强调色填充；带有自己 `background` 的 `.plain` 按钮只显示它的标签。手表的按钮最宽只到屏幕宽度减去两侧边距：拉伸到更宽的列中或在行中伸展时，按钮就是这个宽度，居中显示在拉伸出的空间里，它的 frame（`on layout` 和测试看到的）也就是实际画出的按钮 |
| `Toggle` | 手表的开关 |
| `Slider` | 手表的滑块，两端是减号和加号；获得焦点时可以用数码表冠调节 |
| `Stepper` | 手表的步进器，数值位于减号和加号之间 |
| `TextField` | 点按后打开手表的文字输入（听写、随手写、键盘） |
| `Picker`、`Wheel`、`Segmented` | 用数码表冠转动的滚轮 |
| `DatePicker` | 手表的日期和时间选择器 |
| `Image`、`Symbol` | 图片、SF Symbol |
| `Progress`、`ProgressRing`、`Activity` | 进度条、圆环、加载指示器 |
| `Scroll`、`List` | 用数码表冠滚动的滚动视图，滚动时内容从标题下方经过；`List` 的每一行放在手表的圆角底板上（`appearance: .bare` 时按应用自己的样子绘制）。`Ref` 的 `scrollTo`、`scrollToEnd` 以及 `List` 的 `on scroll` 需要 watchOS 11（watchOS 10 上只能用 `scrollTo(0, 0)` 回到顶部） |
| `Stack` | 手表的导航：页面标题在顶部，有返回按钮，从边缘轻扫可以返回 |
| `Tabs` | 用数码表冠从上到下翻动的页面 |
| `Sheet`、`Popover` | 覆盖整个屏幕的表单，可以用关闭按钮或轻扫关闭 |
| 提醒框、操作表 | 手表的提醒框和确认对话框 |
| 页面的栏按钮 | 第一个按钮，位于顶部的后缘角落 |

需要更大屏幕、指针或另一只手操作的东西不会显示：`WebView`、`Video`、`Canvas`、`Shader` 和 `ColorPicker` 会占据它们的空间，但什么也不画；视图的 `effect` 不起作用，内容原样显示；菜单、轻扫操作、下拉刷新、拖放、选择文字、捏合、旋转、工具提示、按键和键盘焦点都不会发生。

## 适配手腕

在 Apple Watch 和 Wear OS 上 `environment().watch` 都为 true。人们只是瞥一眼手表：把最重要的那一件事大大地显示出来，其余的交给手机。安全区域会让应用避开手表的圆角（圆形手表的边缘）和时间显示，就像在手机上避开刘海一样。

```asuka check
component Today(steps: int, goal: int) {
  let watch = environment().watch

  SafeArea {
    gap: if watch { 4 } else { 12 }
    padding: if watch { 4 } else { 16 }
    Text("{steps}") { font: if watch { .title.bold() } else { .largeTitle.bold() } }
    Text("of {goal} steps") { color: .secondaryLabel }
    if !watch {
      Text("Walk a little more each day: the goal follows you.") { font: .footnote }
    }
  }
}
```

## Apple Watch 上的包

标准库能在手表上运行；平台 SDK 中处理文件、网络和数据的包，只要 watchOS 有它们调用的功能也能运行：`platform/fs`、`platform/http`（URLSession）、`platform/sqlite` 和 `platform/store`。`platform/websocket` 不行：除了音频流之外，watchOS 不允许应用使用 WebSocket 和其他直接连接，所以它在手表上会抛出 `unsupported`。

平台 SDK 的其他包中，手表具备相应服务的都会为手表构建：`platform/device`（设备信息、手腕上的触感、`openURL`）、`secure`、`biometric`、`health`、`location`、`audio`、`speech`、`nowplaying`、`network`、`purchase`、`appleauth`、`notify`、`push`、`crash`、`widget`（复杂功能）和 `companion`。[在 Apple Watch 上](device.md#在-apple-watch-上)列出了每个包和 iPhone 上的不同之处。其余的包在手表上会抛出 `unsupported`，和任何缺少相应功能的平台一样：请检查 `environment().watch`，在手表上不用它们。

## watchOS 上的平台包

平台包的 Swift 只有在 `Package.swift` 的平台列表中列出了 watchOS（或者一个平台都没列）时，才会为 watchOS 构建：

```swift
platforms: [.iOS("16.0"), .watchOS("10.0"), .macOS("11.0")],
```

没有列出 watchOS 的包不会进入手表的构建，它的模块在手表上会抛出 `unsupported`（[平台包](native.md#ios-和-macosswift)）。在手表与 iOS 不同的地方，包的 Swift 用 `#if os(watchOS)` 区分：手表没有 UIKit 视图，所以包的视图（`//asuka:view`）在那里提供的是 SwiftUI 视图（`AnyView`），颜色也是 SwiftUI 的。`Package.swift` 旁边的 `watchOS.entitlements` 写明它对手表应用的权限要求。

## Wear OS

同一个应用也能运行在 Wear OS 手表上（Wear OS 3 及以上）：用的是 Android 宿主，为手表构建，Android 的视图按照 Wear OS 绘制自家控件的样式来呈现。应用代码就是 Android 应用的代码，所以在那里 `@target == .android`，你为 Android 写的文件和分支都可以照常使用；`environment().watch` 为 true，和 Apple Watch 上一样。

### 在 Wear OS 上运行和构建

```sh
asuka dev --target wearos .              # 在 Wear OS 模拟器或手表上运行，保存即重新加载
asuka build --target wearos .            # dist/wearos 中的 .aab，用于 Google Play
asuka build --target wearos --apk .      # 改为生成 .apk，用 adb install 安装
asuka publish --target wearos .          # 构建并上传到 Google Play 的 Wear OS 轨道
```

`asuka dev --target wearos` 会在 adb 能连上的手表（通过 WLAN 调试连接的手表）上运行应用，没有的话就启动一个 Wear OS 模拟器来运行：在 Android Studio 的 Device Manager 里创建一个（选 Wear OS 设备，圆形或方形都可以，再选一个 Wear OS 系统映像）。用 `--device` 可以指定别的设备。和手机上一样，保存后会重新加载，状态保持不变。在模拟器里，扩展控件中的 Rotary input 可以转动表冠。

`asuka build --target wearos` 生成的是独立手表应用：它从手表上的 Play 商店安装，不需要手机就能运行，Google Play 也只会把它提供给手表。它和 Android 构建一样用上传密钥签名（`asuka.toml` 中 `[android]` 的 `keystore` 和 `keyAlias`，以及 `ASUKA_KEYSTORE_PASSWORD`）。它的应用 ID 就是应用本身的 ID，也就是 Android 手机应用的 ID：Google Play 会把两者放在同一个商品详情里。第一次上传之前，先在 Play 管理中心（高级设置 › 设备类型）把 Wear OS 加到这个应用里。`asuka publish --target wearos` 会把构建上传到 Wear OS 设备类型的轨道，也就是 `wear:` 加上 `--track` 的名字（默认 `wear:internal`），版本代码比这个应用所有构建（包括手机的）都大，因此两者不会抢用对方的版本代码。

手表的空中更新是它自己的，和 Apple Watch 一样：`asuka build --target wearos --update` 把更新写到 `dist/wearos/updates`，手表上的 `platform/update` 读取更新源里的 `update-wearos-<fingerprint>.json`。

手表上没有的东西会被去掉，构建时提示一次：分享面板的目标（`shareTarget`）、启动器的 `shortcuts`、主屏幕小组件（手表的小组件就是它的复杂功能和卡片）、电视的启动器。

### Wear OS 手表上显示什么

不设置任何样式的应用看起来就是一个 Wear OS 应用：深色、黑底，使用 Wear 的字号体系和配色，屏幕顶部显示时间。

| 组件 | 在 Wear OS 上 |
|---|---|
| `Text`、`RichText` | Android 的文本，采用 Wear OS 的字号体系，按用户设置的文字大小显示 |
| `Button` | Wear 的胶囊形按钮，高 52dp：色调按钮，`variant: .filled` 时用主色填充 |
| `Toggle`、`Slider`、`Stepper`、`Picker`、`Wheel`、`Segmented`、`DatePicker` | Material 的控件，使用 Wear 的配色；表冠会调节最后一次触摸的 `Slider`、`Wheel`、`Picker` 或 `Segmented` |
| `TextField` | 一个输入框，点开后是手表的键盘和语音输入 |
| `Scroll`、`List` | 用表冠或表圈滚动的滚动视图，内容一直延伸到屏幕的圆形底边；`List` 的行放在 Wear 的卡片底板上（`appearance: .bare` 时按应用自己的绘制），越靠近顶部和底部边缘越小、越淡，和 Wear 自带的列表一样 |
| `Stack` | 界面标题显示在时间下方，第一个栏按钮在标题下方；从左边缘滑动返回（在第一个界面上，系统的滑动手势会关闭应用） |
| `Tabs` | 并排的页面，左右滑动切换，带 Wear 的页面圆点；当前页面没有可滚动的内容时，表冠也会翻页 |
| `Sheet`、`Popover` | 覆盖整个屏幕的面板，滑动即可关闭 |
| `WebView` | 占着它的位置，但是空的：Wear OS 没有 WebView |

### 圆形屏幕

在圆形手表上，安全区域是圆内的正方形（从每条边向内 14.6%，这是 Wear 的指南），堆栈的界面在两侧留出 Wear 的屏幕边距（屏幕宽度的 5.2%）：界面上的内容在屏幕最宽的地方避开圆形边缘，`List` 的卡片底板正好延伸到这条边距。必须完整显示、远离边缘的内容，放在 `SafeArea` 里。

### 复杂功能和卡片

小组件的手表尺寸就是 Wear OS 的复杂功能，和 Apple Watch 上一样：每种带有 `circular`、`corner`、`inline` 或 `rectangular` 尺寸的小组件都是一个复杂功能数据源，表盘的选择器按它的 `name` 列出它。`widget.set` 负责填充它，和填充手机的小组件一样，表盘再用自己的样式绘制这一条目：`circular` 显示为短文本（`value` 加上 `title`）、`progress` 的仪表（需要 `showProgress`）或 `symbol`；`corner` 显示为短文本或仪表；`inline` 显示为短文本；`rectangular` 显示为长文本（`value` 和 `body`）。带有 `until` 的条目显示剩余时间，由表盘倒数。同一种小组件的条目构成一条时间线：每个条目从它的时间开始显示，不需要应用在运行。

`rectangular` 的小组件同时也是一张卡片（tile），就像它在 Apple Watch 的智能叠放里那样：表盘旁边的卡片显示它的条目，`title` 在顶部，`symbol`、`value` 和 `body` 在中间，`progress` 是沿屏幕边缘的一圈圆环，`caption` 在底部。点按会用条目的 `url` 打开应用。

### 屏幕常亮

手腕放下后，应用会继续留在手表的常亮屏幕上，变暗并变成灰色，和 Wear OS 应用的环境模式画面一样，变化的内容也会照常显示（手表每分钟唤醒一次应用）。在需要防烧屏的屏幕上，应用每分钟会移动几个像素。应用不会收到通知，这一点和 Apple Watch 一样。

### 触感反馈

`device.haptic` 会在手表的振动马达上播放手表自己的效果：`.selection` 是一次轻跳，几种冲击是一次点击，`.success` 是渐强的两次轻敲，`.warning` 是两次重敲，`.error` 是三次，不受手表触摸反馈设置的影响。

### Wear OS 没有的 Apple Watch 功能

- `platform/companion` 是 Apple 的 WatchConnectivity：在 Wear OS 上 `available()` 为 false，调用会抛出 `unsupported`。要和手机应用通信，请通过你的服务器，用 `platform/http` 或 `platform/websocket`。
- `platform/health` 用的是 Health Connect，它只在手机上：在手表上 `health.available()` 为 false。两种手表上 Asuka 都没有健身记录会话（Apple 的 HKWorkoutSession、Wear OS 的 Health Services）。
- 复杂功能和卡片显示的是条目的字段：应用自己的小组件 `layout`（以及 `sizes`）在 Apple Watch 和手机上会绘制，在 Wear OS 上不会，因为 Wear OS 的表盘自己绘制复杂功能。小组件的 `params` 不提供：它的复杂功能和卡片显示不带配置设置的条目。
- `WebView` 什么也不显示，和 Apple Watch 上一样。

和 Apple Watch 不同，`asuka dev` 可以通过 adb 直接在 Wear OS 手表上运行。
