# パッケージ

パッケージを使うと、Asuka のコードを複数のアプリで共有できます。共有できるのは、コンポーネント、ストア、関数、プラットフォームパッケージ（Swift、Kotlin、JavaScript、C のコードを含む）、C（ソース、またはベンダーのビルド済みライブラリ）です。パッケージは、あるバージョンの git リポジトリです。登録が必要なレジストリも、アップロードするものもありません。パッケージを公開するとは、タグを push することです。

## 純粋なパッケージとプラットフォームパッケージ

パッケージには二つの種類があり、どちらなのかは CLI が中身から判断します。

- **プラットフォームパッケージ**は、プラットフォームのコードを呼び出します。自分で宣言している（`platform fn`、`platform interface`、`platform component`、`extern` 宣言、`asuka.toml` の `[c]` にある自前の C）か、そうしたパッケージを import しています。`platform/...` のパッケージや、プラットフォームパッケージである依存パッケージを import していれば、何段階先であってもプラットフォームパッケージです。
- それ以外のパッケージは**純粋**です。計算し、型を定義し、UI を組み立てるだけで、プログラムの外にあるものには触れません。ファイルも、ネットワークも、時計も、デバイスも使いません。

UI はプラットフォームのコードではありません。コンポーネント、状態、タスク、要素（`Text`、`Column`、`Button` など）は言語のもので、どのターゲットでも描画されます。そのため、チャートのパッケージは純粋です。独自のビューを宣言するパッケージ（各ターゲットのコードが描く `platform component MapView`）は、プラットフォームパッケージです。

パッケージがどちらなのかは、`asuka.toml` には書きません。`asuka add` は追加したときに、理由とあわせてそれを伝えます（「it imports platform/http」「it declares platform component MapView」）。新しいバージョンで種類が変わったときは `asuka update` が伝え、`asuka doc`、`asuka pkg check`、エディタで import にホバーしたときにも表示されます。純粋なパッケージは、誰が書いたものであっても、あなたのファイルを読んだり、表示する内容を送信したりできません。プラットフォームパッケージにはそれができるので、そうと明示されます。

パッケージを純粋に保つには、外の世界から必要なものを自分で import せず、呼び出し側から関数や値として受け取ります。

```asuka
// charts：純粋。何で取得するかは渡してもらう。
pub fn load(url: string, get: async fn(string) throws -> bytes) async throws -> Series { … }
```

```asuka
// アプリが副作用を渡す。
import platform/http
import charts

async fn get(url: string) throws -> bytes = (try await http.get(url)).body

component Sales {
  let series = load charts.load("https://…", get: get)
  charts.LineChart(series.value ?? .empty)
}
```

こうしておけば、テストではフェイクを渡せますし、どのターゲットでも動きます。

## パッケージの使い方

```sh
asuka add https://github.com/acme/charts           # 最新のバージョン
asuka add https://github.com/acme/charts@v1.2.0    # バージョンを指定
asuka add https://github.com/acme/mono@latest/icons  # リポジトリのディレクトリにあるパッケージ
asuka add ../colors                                # プロジェクトの隣のディレクトリ
asuka remove charts
```

`asuka add` はパッケージを取得し、ファイルのハッシュを計算して、その名前で `asuka.toml` に一行書き込み、それが何かを伝えます。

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

あとは名前でインポートします。

```asuka
import charts

charts.LineChart(points) { height: 200 }
```

`asuka dev`、`asuka build`、`asuka test` は、`asuka.toml` に書かれたパッケージを初回に取得し、以降はそれを使います。`asuka fetch` はすべてを前もって取得します（CI 向け）。

### 依存関係の書き方

| asuka.toml の記述 | 意味 |
|---|---|
| `charts = "https://github.com/acme/charts@v1.3.0#sha256:…"` | タグを指定したリポジトリと、そのファイルのハッシュ |
| `icons = "https://github.com/acme/mono@v2.0.1/icons#sha256:…"` | リポジトリのディレクトリにあるパッケージ。タグは `icons/v2.0.1` |
| `colors = "../colors"` | プロジェクトの隣にあるディレクトリ。両方を並行して開発するとき |

キーはパッケージの名前で、一語（英字、数字、`_`）です。コードはこの名前で import します。`@` の後ろはタグ（またはコミット）です。`#` の後ろのハッシュは、パッケージのファイルそれぞれのパスと内容をソート順に並べた SHA-256 で、Go のモジュールのハッシュと同じ方式です。ファイルをどう取得しても同じ値になります。タグが動いていたり、ダウンロードした内容が変わっていたりするとハッシュが一致せず、その中身は一切使われません。

ハッシュは `asuka add` が書くので、自分で書く必要はありません。ハッシュ付きの一行をまるごと渡すこともでき（`asuka pkg publish` が表示する形）、そのときはファイルをハッシュと照合します。

ディレクトリの指定は、二つのパッケージを同時に開発するためのものです。公開するパッケージには書けません。

### パッケージの取得元

GitHub、GitLab、Codeberg のリポジトリのタグは、それぞれの tarball として取得します（リクエスト一回、git は不要）。ほかのリポジトリは `git` で取得します。プライベートなリポジトリは `~/.netrc` の認証情報で、GitHub のものは `GITHUB_TOKEN` で取得します。

各パッケージのファイルは、ハッシュをキーにしてビルドキャッシュにコンピューターごとに一度だけ保存されます。同じバージョンを使うプロジェクトはすべてそれを共有し、すべて取得済みであればオフラインでもビルドできます。`asuka cache clean` は、取得したパッケージも含めてキャッシュを空にします。パッケージの中身が取得時に実行されることはありません。インストールスクリプトはありません。

### バージョンの選び方

ビルドされるのは `asuka.toml` に書かれたものそのものです。バージョンの解決はなく、ハッシュがロックの役割を果たします。そのため、誰かが新しいタグを付けたからといってビルドが変わることはありません。

一つのアプリの中で、各パッケージのバージョンは**一つ**です。二つのパッケージが同じパッケージの同じバージョンを指定していれば、それを共有します。違うバージョンを指定していればビルドは失敗し、両方のバージョンと、それぞれをどのパッケージが持ち込んだかが表示されます。解決するには、アプリ自身の `asuka.toml` でそのパッケージを指定します。すると、ビルド内のすべてのパッケージがそのバージョンを使います。

### 更新

```sh
asuka update                  # 各依存パッケージの新しいタグ
asuka update charts --yes     # charts の最新版を書き込む
```

`asuka update` は、依存パッケージのリポジトリにある新しいバージョンのタグを一覧にします。`--yes` を付けると、それぞれの最新版を取得し、ハッシュを計算して書き込みます。そのとき種類が変わったパッケージがあれば伝えます（`platform/http` を import するようになった純粋なパッケージは、プラットフォームパッケージになります）。チャートのライブラリがいつの間にかネットワークを使い始めていた、ということは起きません。

```text
charts       v1.2.0 → v1.3.0
             was pure; now a platform package: imports platform/http (load.asuka:3), which …
```

## パッケージの作成

パッケージは、`asuka.toml` と `.asuka` ファイルを置いたディレクトリです。`asuka pkg new ./charts` で作成でき、`asuka.toml`、関数とそのテストブロックを書いたファイル、`AGENTS.md` ができます（`asuka new` はアプリとプログラムを作ります）。

```toml
name = "charts"
version = "1.2.0"
description = "Charts drawn with Asuka's Canvas"
license = "MIT"
repository = "https://github.com/acme/charts"

[dependencies]
colors = "https://github.com/acme/colors@v0.3.0#sha256:…"
```

アプリが import するのは、パッケージの `pub` 宣言です。パッケージにはプラットフォームのコード（[プラットフォームパッケージ](native.md)）や C（自前のソース、またはベンダーのビルド済みライブラリ。[Asuka から C を呼び出す](c.md)）を含めることもできます。どちらかを含むパッケージは、プラットフォームパッケージです。

### ドキュメントを書く

パッケージのドキュメントはソースに書きます。最初の宣言の上にある `// Package <name> …` というコメントでパッケージが何かを説明し、`pub` 宣言のすぐ上の `///` コメントでその宣言が何をするかを書きます。構造体のフィールド、列挙型のケース、メソッドの上の `///` コメントは、それぞれが何かを説明します。周りより 2 文字深くインデントした行は例で、Asuka のコードとして表示されます。

```asuka
// Package charts は Asuka の Canvas でチャートを描きます。棒、折れ線、
// 円グラフがあり、データが変わるとアニメーションします。
//
//   Bars(data: sales) { color: .blue }

/// 値ごとに棒を一本描き、最大値に合わせて縮尺します。
pub component Bars(data: [float]) {
  …
}
```

`asuka doc` はパッケージのドキュメントを Markdown で出力します。まずパッケージのコメントと、純粋なパッケージかプラットフォームパッケージか、次に `pub` 宣言それぞれのシグネチャとコメントが、関数、コンポーネント、store、型に分けて並びます。インポートパス、ディレクトリ、または何も渡さなければ（このディレクトリのパッケージ）そのパッケージを、名前を加えればその宣言だけを出力します。

```sh
asuka doc                         # このディレクトリのパッケージ
asuka doc colors                  # 依存パッケージ
asuka doc std/time Time.add       # 一つの宣言
asuka doc ./charts -o API.md      # ファイルに書き出す
```

このサイトの標準ライブラリとプラットフォーム SDK のページも、同じようにソースから作られています。エディタでは、ホバーすると `///` コメントが表示されます（[エディタ](development.md#エディター)）。

### 公開

```text
$ cd charts && asuka pkg publish
checked  charts 1.3.0: pure, its tests passed, every pub declaration documented
tagged   v1.3.0 (3f9a2c1), pushed to origin
add it with:
  asuka add https://github.com/acme/charts@v1.3.0#sha256:9f2c…
```

`asuka pkg publish` はパッケージを検査し、コミットにバージョンのタグを付けて、そのタグを push します。アーカイブも、アップロードも、リリースの作成もありません。`asuka pkg check` は、タグを付けずに同じ検査をします。

- **マニフェスト**：`name`、`version`（セマンティックバージョン。タグの名前になります）、`description`、`license`。すでにタグがあるバージョンはエラーです。タグが指すものは決して変わらないので、バージョンを上げてください。
- **パッケージ**：ディレクトリの依存関係がないこと、すべてのターゲットでコンパイルできること、テストが通ること、すべての `pub` 宣言に `///` コメントがあること、プラットフォームパッケージなら生成コードが最新であること。どちらのコマンドも、純粋なパッケージかプラットフォームパッケージかを、理由とあわせて表示します。
- **作業ツリー**がクリーンであること（`publish` のとき）。タグが、検査したものを指すようにするためです。

タグは `v<version>`（`v1.3.0`）です。複数のパッケージを置いたリポジトリのディレクトリにあるパッケージは、`<dir>/v<version>`（`icons/v2.0.1`）になります。`--remote` で push 先のリモートを指定できます（デフォルトは `origin`）。表示される一行を、ほかの人が追加します。

## 標準ライブラリとプラットフォーム SDK

`std/json`、`std/time` などの標準ライブラリと、`platform/http`、`platform/camera` などのプラットフォーム SDK のパッケージは CLI に同梱され、CLI と同じバージョンで管理されます。`asuka add` は必要ありません。標準ライブラリは純粋で、プラットフォーム SDK はデバイス、OS、ネットワークに触れるものです。パッケージに `std/` や `platform/` で始まる名前は付けられません（`asuka add` は受け付けません）。それぞれの API はリファレンスにあります：[標準ライブラリ](std.md)と[プラットフォーム SDK](platform.md)（ターミナルでは `asuka doc std/time`）。
