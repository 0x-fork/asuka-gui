# Apple Watch と Wear OS

Asuka のアプリは Apple Watch でも、ウォッチ純正のコントロールを使って動きます。スマートフォンでスマートフォンのコントロールを使うのと同じです。ボタン、トグル、スライダー、ステッパー、ピッカー、リストは SwiftUI のもので、ナビゲーションやアラートも watchOS 自身が描き、スクロールするものは Digital Crown でスクロールします。Asuka はほかのプラットフォームと同じようにアプリをレイアウトするので、スマートフォン向けに書いた画面も、手首の上では同じ画面のまま、サイズに合わせて表示されます。

ウォッチでも同じコードが動きます。ウォッチのアプリは iOS アプリのコードからビルドされるので、Apple TV と同じく `@target == .iOS` です。iOS 向けのファイルや分岐はそのまま使えます。`environment().watch` を見れば、アプリがウォッチで動いていることがわかります。表示するものを少なく、大きくするのに使います。

Wear OS のウォッチでも、Android アプリのコードから動きます。[Wear OS](#wear-os) を参照してください。それより前の節は Apple Watch の話です。

## 実行する

```sh
asuka dev --target watchos .                  # ウォッチのシミュレーターで実行し、保存のたびに再読み込み
asuka build --target watchos --simulator .    # シミュレーター用のリリース .app
asuka build --target watchos .                # ウォッチ単体アプリの .ipa（dist/watchos に出力）
asuka publish --target watchos .              # ビルドして App Store Connect にアップロード（TestFlight 用）
```

`asuka dev --target watchos` は、Apple Watch のシミュレーターでアプリを動かします。起動中のものがあればそれを、なければ最新の Apple Watch Series のシミュレーターを使い、一台もなければ作って起動します（`--device` でほかのものを指定できます）。保存するとスマートフォンと同じように、状態を保ったまま再読み込みされます。ウォッチのシミュレーターは Xcode の watchOS プラットフォームと一緒にインストールされます。Xcode › Settings › Components から入れるか、`xcodebuild -downloadPlatform watchOS` を実行してください。シミュレーターでは、マウスのホイールやトラックパッドでのスクロールが Digital Crown を回す操作になります。

`asuka dev` が動くのはウォッチのシミュレーターで、実機のウォッチではありません。再読み込みに必要な、コンピューターへの接続を watchOS がアプリに許さないためです。実機のウォッチで試すには、リリースビルドを TestFlight で入れてください。

## ビルドと公開

`asuka build --target watchos` は、ウォッチ単体で動くアプリを作ります。ウォッチの App Store からインストールでき、iPhone のアプリがなくても動きます（watchOS 10 以降）。実行ファイルは watchOS 10 が動くすべての Apple Watch、つまり Series 4 以降で動きます。`dist/watchos` の `.ipa` は、App Store Connect がウォッチ単体アプリとして受け付ける形です。ウォッチのアプリを、それを運ぶためだけの小さな iPhone アプリに入れたもので、この iPhone アプリがスマートフォンに表示されることはありません。（iPhone アプリがウォッチのアプリを運ぶ場合は、iPhone アプリと一緒にビルドされます。[iPhone アプリと一緒に](#iphone-アプリと一緒に)を参照してください。）

署名には、チームのプロビジョニングプロファイルが二つ必要です。一つはウォッチのアプリ用の watchOS のプロファイルで、その ID はアプリの ID に `.watchkitapp` を付けたものです（`dev.asuka.counter.watchkitapp` など）。もう一つはアプリの ID そのもの、つまり App Store Connect のレコードの ID 用の iOS のプロファイルです。どちらも developer.apple.com で作ってください（Profiles › +）。デフォルトは App Store 配布用で、`--distribution` でも選べます。ウォッチのアプリのプロファイルは `--profile` か `asuka.toml` の `[watch]` の `profile` で（[asuka.toml](asuka-toml.md#watch)）、iPhone アプリのものは `ios.profile` で選べます。

`asuka publish --target watchos` は、このビルドを作って App Store Connect にアップロードします。`--target ios` が iPhone アプリをアップロードするのと同じで（[ストアへの公開](shipping.md#ストアへの公開)）、オプションも同じです。`--groups` で TestFlight のグループに配り、`--notes` で新しい内容を書き、`--review` で App 審査に提出し、`--no-wait` でアップロードが済んだところで終わり、`--file` で前にビルドした `.ipa` をアップロードします。ウォッチ単体アプリは App Store Connect では iOS アプリのレコードです（iPhone アプリと同じように、アプリの ID で作ってください）。ビルド、バージョン、審査はそのレコードの iOS プラットフォームのもので、App Store はウォッチにだけそれを提供します。

アプリのアイコンは `asuka.toml` の `icon` で、ウォッチはこれを円形に表示します。大事なものはアイコンの中央に置いてください。

## アプリのコードのアップデート

App Store のリリースのあいだ、ウォッチのアプリもスマートフォンのアプリと同じように、コードを無線で更新できます（[アプリのコードのアップデート](shipping.md#スマートフォンアプリのコードのアップデート)）。`asuka.toml` の `[updates]` を付けてビルドし、ウォッチのビルド向けにアップデートを公開します。

```sh
asuka build --target watchos --update        # dist/watchos/updates に、署名したアップデートとそのマニフェストを書き出す
asuka publish --target watchos --update      # 作って、[updates] の指定先にアップロードする
```

ウォッチのアップデートは独立しています。ウォッチのビルドのフィンガープリントはウォッチ自身のネイティブ部分（そのホストと、watchOS 向けにビルドされたパッケージ）から計算され、ウォッチの `platform/update` はフィードの `update-watchos-<フィンガープリント>.json` を読むので、iPhone とウォッチが互いのアップデートを受け取ることはありません。変更を届けたいプラットフォームごとに公開してください。アップデートはアプリのディレクトリ（Application Support）に保存され、あるアップデートの起動が 2 回続けて最初の数秒で終わると、スマートフォンと同じくビルド自身のコードに戻ります。

## iPhone アプリと一緒に

iPhone アプリとそのウォッチのアプリの両方を持つアプリは、`asuka.toml` にそう書きます。

```toml
[watch]
companion = true
```

すると `asuka build --target ios` は同じコードからウォッチのアプリもビルドし、iPhone アプリの `Watch` フォルダに入れます。`.ipa` も App Store Connect のレコードも一つで、`asuka publish --target ios` が両方をアップロードします。iPhone アプリをインストールすると、ペアリングしたウォッチにウォッチのアプリが提案されます。ウォッチのアプリはウォッチの App Store から単独でもインストールでき、iPhone が近くになくても動きます。実機向けのビルドは、iPhone アプリのプロファイルとは別に、`<id>.watchkitapp` の watchOS のプロファイル（`[watch]` の `profile`、または最も合うもの）で署名します。`asuka build --target watchos --simulator` は、これまでどおりシミュレーター用にウォッチのアプリだけをビルドします。

二つのアプリは `platform/companion`（Apple の WatchConnectivity）でやりとりします。どちら側でも呼び出しは同じで、iPhone では相手がウォッチのアプリ、ウォッチでは相手が iPhone アプリです。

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

- `companion.status()`（追跡されます）は、相手がいるかどうかを表します。`paired`、`installed`、そして今メッセージに答えられるかどうかの `reachable` です。`available()` と `reachable()` はその短縮形です。
- `send(text)` は相手にメッセージを送り（相手に届く状態である必要があります）、相手の `reply` を返します。`queue(text)` は相手が次に動いたときのためにメッセージを残し、このアプリが終了したあとでも順番どおりに届けます。`messages()` はその両方を読み、最初に読む前に届いていたものも含みます。
- `setContext(text)` は、こちら側の最新の状態を相手のために保存し、相手は `context()`（追跡されます）でそれを読みます。届くのは最新のものだけです。
- `sendFile(path, metadata:)` はファイルをバックグラウンドで送ります。`files()` は届いたファイルを返し、それらはアプリのディレクトリに移されています。

メッセージはテキストです。運ぶ内容は `std/json` でエンコードしてください。相手のいない端末（iPad、Android、デスクトップ）では `available()` は false で、呼び出しは `CompanionError.unavailable` を投げます。テストでは `companion.fake()` で偽の相手を入れられます。シミュレーターで二つを一緒に試すには、ウォッチのシミュレーターと iPhone のシミュレーターをペアリングし（`xcrun simctl pair <ウォッチ> <iPhone>`）、両方を起動して、それぞれのアプリのシミュレーター用ビルドをインストールします。iPhone アプリは iPhone に、そのウォッチアプリ（iPhone アプリの `Watch` フォルダーの中）はウォッチに入れます。シミュレーター同士ではメッセージとコンテキストは届きますが、`queue` のメッセージと `sendFile` のファイルは届きません。この二つは実機のウォッチと iPhone で試してください。

## コンプリケーション

ウォッチのウィジェットはコンプリケーションです。文字盤にも、スマートスタックにも表示されます。`asuka.toml` の `widgets` のうち、ウォッチにあるサイズのもので、`circular`、`rectangular`、`inline`（iPhone ではロック画面のサイズ）と、ウォッチ独自の `corner` です。

```toml
[[widgets]]
kind = "steps"
name = "Steps"
description = "Today's steps"
sizes = ["small", "circular", "rectangular", "corner"]
```

ウォッチのアプリは、iPhone アプリがウィジェットを埋めるのと同じように `platform/widget` で中身を埋めます。ウォッチのアプリのコードで `widget.set("steps", widget.Entry(...))` を呼ぶと、ウォッチの文字盤に表示されます。`corner` は `symbol` と `value`、または `progress` のゲージを、画面の縁に沿って曲げて表示します。アプリ独自のレイアウト（`layout`、`sizes[.corner]`）はどのサイズでも描けます。ウォッチのサイズを持たない種類は iPhone だけのもので、`corner` はウォッチだけのものです。

CLI はウォッチのウィジェット拡張機能（WidgetKit のもので、ID は `<ウォッチのアプリの ID>.widgets`）をウォッチのアプリに組み込み、両者で App Group を共有します。実機向けのビルドはそれを `<id>.watchkitapp.widgets` の watchOS のプロファイル（`[watch]` の `widgetProfile`、または最も合うもの）で署名します。どちらのプロファイルにも App Groups ケイパビリティが必要です。

## ウォッチに表示されるもの

watchOS に対応するコントロールがあれば、それぞれの要素はウォッチ純正のコントロールになります。

| コンポーネント | Apple Watch では |
|---|---|
| `Text`、`RichText` | SwiftUI のテキスト。ウォッチのシステムフォントで、ユーザーの文字サイズに従います。リッチテキストはスタイルとリンクの色を保ちますが、インラインのコンポーネントは表示しません |
| `Button` | ウォッチのボタン。角の丸いカプセル形で、`variant: .filled` ではアクセントカラーで塗られます。独自の `background` を持つ `.plain` のボタンはラベルだけになります。ウォッチのボタンは画面幅から左右の余白を引いた幅より広くならないため、それより広い列に引き伸ばされたり行の中で伸ばされたりしたボタンはその幅になり、伸ばされた範囲の中央に置かれます。フレーム（`on layout` やテストから見えるもの）も実際に描かれたボタンと同じです |
| `Toggle` | ウォッチのスイッチ |
| `Slider` | ウォッチのスライダー。両端にマイナスとプラスがあり、フォーカスがあるときは Digital Crown で動かせます |
| `Stepper` | ウォッチのステッパー。値がマイナスとプラスのあいだに表示されます |
| `TextField` | タップするとウォッチの文字入力（音声入力、スクリブル、キーボード）が開きます |
| `Picker`、`Wheel`、`Segmented` | Digital Crown で回すホイール |
| `DatePicker` | ウォッチの日付と時刻のピッカー |
| `Image`、`Symbol` | 画像、SF Symbol |
| `Progress`、`ProgressRing`、`Activity` | バー、リング、インジケーター |
| `Scroll`、`List` | Digital Crown でスクロールするスクロールビュー。スクロールすると内容はタイトルの下をくぐります。`List` の行はウォッチのプラッターに載ります（`appearance: .bare` ではアプリが描くとおり）。`Ref` の `scrollTo` と `scrollToEnd`、`List` の `on scroll` には watchOS 11 が必要です（watchOS 10 では先頭に戻る `scrollTo(0, 0)` だけ） |
| `Stack` | ウォッチのナビゲーション。画面のタイトルが上にあり、戻るボタンと端からのスワイプで戻れます |
| `Tabs` | Digital Crown で上から下へめくるページ |
| `Sheet`、`Popover` | 画面全体を覆うシートで、閉じるボタンかスワイプで閉じます |
| アラート、アクションシート | ウォッチのアラートと確認ダイアログ |
| 画面のバーボタン | 最初の一つが、上部の末尾側の角に表示されます |

大きな画面やポインター、もう一方の手を必要とするものは表示されません。`WebView`、`Video`、`Canvas`、`Shader`、`ColorPicker` は場所だけ取って何も描かず、ビューの `effect` はかからずに内容がそのまま表示され、メニュー、スワイプアクション、引っ張って更新、ドラッグ＆ドロップ、テキストの選択、ピンチ、回転、ツールチップ、キー、キーボードのフォーカスは起こりません。

## 手首に合わせる

Apple Watch でも Wear OS でも `environment().watch` が true になります。ウォッチはちらっと見るものです。大事な一つのことを大きく見せ、残りはスマートフォンに任せましょう。セーフエリアは、スマートフォンでノッチを避けるのと同じように、ウォッチの丸い角（丸いウォッチなら画面の縁）と時刻の表示を避けてくれます。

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

## Apple Watch のパッケージ

標準ライブラリはウォッチでも動きます。ファイル、ネットワーク、データを扱うプラットフォーム SDK のパッケージも、呼び出す機能が watchOS にあれば動きます。`platform/fs`、`platform/http`（URLSession）、`platform/sqlite`、`platform/store` です。`platform/websocket` は動きません。watchOS は音声のストリーミング以外で、アプリが WebSocket などの直接の接続を使うことを許さないため、ウォッチでは `unsupported` を投げます。

プラットフォーム SDK のそれ以外のパッケージのうち、ウォッチにそのサービスがあるものはウォッチ向けにビルドされます。`platform/device`（端末の情報、手首への触覚、`openURL`）、`secure`、`biometric`、`health`、`location`、`audio`、`speech`、`nowplaying`、`network`、`purchase`、`appleauth`、`notify`、`push`、`crash`、`widget`（コンプリケーション）、`companion` です。それぞれが iPhone とどう違うかは [Apple Watch の場合](device.md#apple-watch-の場合)にあります。ほかのパッケージはウォッチでは、その機能を持たないほかのプラットフォームと同じく `unsupported` を投げます。`environment().watch` を確認して、ウォッチでは使わないようにしてください。

## watchOS のプラットフォームパッケージ

プラットフォームパッケージの Swift は、`Package.swift` のプラットフォームに watchOS が挙がっているとき（または一つも挙がっていないとき）に watchOS 向けにビルドされます。

```swift
platforms: [.iOS("16.0"), .watchOS("10.0"), .macOS("11.0")],
```

watchOS を挙げていないパッケージはウォッチのビルドから外れ、そのモジュールはウォッチでは `unsupported` を投げます（[プラットフォームパッケージ](native.md#ios-と-macosswift)）。ウォッチが iOS と違うところでは、パッケージの Swift で `#if os(watchOS)` を使って分けます。ウォッチには UIKit のビューがないので、パッケージのビュー（`//asuka:view`）はそこでは SwiftUI のビュー（`AnyView`）を返し、色も SwiftUI のものになります。ウォッチのアプリに必要なエンタイトルメントは、`Package.swift` の隣の `watchOS.entitlements` に書きます。

## Wear OS

同じアプリは Wear OS のウォッチ（Wear OS 3 以降）でも動きます。ウォッチ向けにビルドした Android ホストで、Android のビューを Wear OS 自身のコントロールと同じ見た目で表示します。アプリのコードは Android アプリのものなので `@target == .android` になり、Android 向けのファイルや分岐はそのまま使えます。Apple Watch と同じく `environment().watch` は true です。

### Wear OS での実行とビルド

```sh
asuka dev --target wearos .              # Wear OS のエミュレーターかウォッチで実行し、保存のたびに再読み込み
asuka build --target wearos .            # Google Play 向けの .aab を dist/wearos に
asuka build --target wearos --apk .      # 代わりに adb install でインストールする .apk を
asuka publish --target wearos .          # ビルドして Google Play の Wear OS トラックにアップロード
```

`asuka dev --target wearos` は、adb がつながるウォッチ（Wi-Fi デバッグでつないだウォッチ）があればそこで、なければ Wear OS エミュレーターを起動してアプリを動かします。エミュレーターは Android Studio の Device Manager で作ります（Wear OS のデバイス（丸型でも角型でも）と Wear OS のシステムイメージを選びます）。別のデバイスは `--device` で指定します。スマートフォンと同じく、保存すると状態を保ったまま再読み込みされます。エミュレーターでは、拡張コントロールの Rotary input でクラウンを回せます。

`asuka build --target wearos` が作るのはスタンドアロンのウォッチアプリです。ウォッチの Play ストアからインストールされ、スマートフォンなしで動き、Google Play はウォッチにだけ提供します。Android のビルドと同じくアップロード鍵で署名します（`asuka.toml` の `[android]` の `keystore` と `keyAlias`、それに `ASUKA_KEYSTORE_PASSWORD`）。アプリ ID はアプリ自身のもの、つまり Android のスマートフォンアプリと同じで、Google Play は両方を一つのストア掲載情報にまとめます。最初のアップロードの前に、Play Console（詳細設定 › フォーム ファクタ）でこのアプリに Wear OS を追加してください。`asuka publish --target wearos` はビルドを Wear OS フォーム ファクタのトラック、つまり `wear:` に `--track` の名前を付けたもの（既定は `wear:internal`）にアップロードします。バージョンコードはスマートフォンのものも含めたこのアプリのどのビルドよりも大きくなるので、互いに取り合うことはありません。

ウォッチの無線アップデートは Apple Watch と同じくウォッチ専用です。`asuka build --target wearos --update` が `dist/wearos/updates` に書き出し、ウォッチ上の `platform/update` はフィードの `update-wearos-<fingerprint>.json` を読みます。

ウォッチにないものは外され、ビルド時に一度だけ知らされます。共有シートの受け取り先（`shareTarget`）、ランチャーの `shortcuts`、ホーム画面のウィジェット（ウォッチのウィジェットはコンプリケーションとタイルです）、テレビのランチャーです。

### Wear OS のウォッチに表示されるもの

スタイルを何も指定しないアプリは Wear OS のアプリらしく見えます。ダークで黒地、Wear の文字サイズの体系と配色を使い、画面上部に時刻が出ます。

| コンポーネント | Wear OS では |
|---|---|
| `Text`、`RichText` | Android のテキスト。Wear OS の文字サイズの体系で、ユーザーの文字サイズに合わせて表示 |
| `Button` | 高さ 52dp の、Wear の錠剤型のボタン。トーナルボタン、`variant: .filled` ではプライマリカラーで塗りつぶし |
| `Toggle`、`Slider`、`Stepper`、`Picker`、`Wheel`、`Segmented`、`DatePicker` | Wear の配色の Material のコントロール。最後に触れた `Slider`、`Wheel`、`Picker`、`Segmented` はクラウンで動かせる |
| `TextField` | タップするとウォッチのキーボードと音声入力が開くフィールド |
| `Scroll`、`List` | クラウンやベゼルでスクロールするスクロールビュー。内容は画面の丸い下端まで続く。`List` の行は Wear のプラッターに載り（`appearance: .bare` ならアプリが描いたまま）、Wear 自身のリストと同じく、上下の端に近づくほど小さく薄くなる |
| `Stack` | 画面のタイトルは時刻の下、最初のバーボタンはタイトルの下。左端からのスワイプで戻る（最初の画面では、システムのスワイプがアプリを閉じる） |
| `Tabs` | 横に並んだページを左右にスワイプして切り替え、Wear のページインジケーターの点が付く。スクロールするものがないページでは、クラウンでもページをめくれる |
| `Sheet`、`Popover` | 画面全体を覆うシートで、スワイプで閉じる |
| `WebView` | 場所は取るが空のまま。Wear OS には WebView がない |

### 丸い画面

丸いウォッチでは、セーフエリアは円に内接する正方形（各辺から画面の 14.6% 内側、Wear のガイドライン）です。スタックの画面は両側に Wear の画面マージン（画面の幅の 5.2%）を空けるので、画面の内容はいちばん幅の広いところで丸い縁を避け、`List` のプラッターはちょうどそのマージンまで広がります。縁から離して丸ごと見せたいものは `SafeArea` に入れてください。

### コンプリケーションとタイル

ウィジェットのウォッチ向けサイズは、Apple Watch と同じく Wear OS のコンプリケーションになります。`circular`、`corner`、`inline`、`rectangular` のいずれかのサイズを持つ種類はそれぞれコンプリケーションのデータソースになり、ウォッチフェイスの選択画面に `name` で並びます。スマートフォンのウィジェットと同じく `widget.set` が中身を入れ、ウォッチフェイスがそのエントリを自分のスタイルで描きます。`circular` は短いテキスト（`value` と `title`）、`progress` のゲージ（`showProgress` があるとき）、または `symbol`。`corner` は短いテキストかゲージ。`inline` は短いテキスト。`rectangular` は長いテキスト（`value` と `body`）です。`until` のあるエントリは残り時間を表示し、ウォッチフェイスがカウントダウンします。一つの種類のエントリはタイムラインになり、それぞれ自分の時刻から、アプリが動いていなくても表示されます。

`rectangular` の種類は、Apple Watch のスマートスタックと同じようにタイルにもなります。ウォッチフェイスの横に並ぶタイルにエントリが表示され、`title` が上、`symbol` と `value` と `body` が中央、`progress` は画面の縁に沿ったリング、`caption` が下に出ます。タップするとエントリの `url` でアプリが開きます。

### 常時表示

手首を下ろしても、アプリはウォッチの常時表示画面に残ります。Wear OS アプリのアンビエント画面と同じように暗くグレーになり、変化した内容も表示されます（ウォッチは毎分アプリを起こします）。焼き付き防止が必要な画面では、アプリが毎分数ピクセルずつ動きます。Apple Watch と同じく、アプリには知らされません。

### 触覚フィードバック

`device.haptic` は、ウォッチのタッチフィードバックの設定にかかわらず、ウォッチ自身の効果をバイブレーターで鳴らします。`.selection` は軽いティック、各インパクトはクリック、`.success` は強まっていく 2 回のタップ、`.warning` は強い 2 回のタップ、`.error` は 3 回です。

### Apple Watch にあって Wear OS にないもの

- `platform/companion` は Apple の WatchConnectivity です。Wear OS では `available()` が false で、呼び出しは `unsupported` を投げます。スマートフォンのアプリとはサーバーを介して、`platform/http` や `platform/websocket` でやり取りしてください。
- `platform/health` はスマートフォンにしかない Health Connect を使うので、ウォッチでは `health.available()` が false です。どちらのウォッチでも、Asuka にはワークアウトのセッション（Apple の HKWorkoutSession、Wear OS の Health Services）がありません。
- コンプリケーションとタイルが表示するのはエントリの項目です。アプリ独自のウィジェットの `layout`（と `sizes`）は Apple Watch とスマートフォンでは描かれますが、コンプリケーションをウォッチフェイス自身が描く Wear OS では描かれません。種類の `params` も提供されず、コンプリケーションとタイルは構成なしで設定されたエントリを表示します。
- `WebView` は Apple Watch と同じく何も描きません。

Apple Watch と違って、`asuka dev` は adb を通じて Wear OS のウォッチそのものでも動きます。
