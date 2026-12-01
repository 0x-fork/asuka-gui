# 宣言

```asuka
let pi = 3.14159             // 定数
var total = 0                // 変数
state count = 0              // 状態：UI が追従する値
state shown = count          // 書き込まれるまで count に追従する状態
```

型は推論されます。書いたほうがわかりやすいところでは明示します（`let ids: [int] = []`）。

`type` は、ファイルのトップレベルで型に名前を付けます（`type Pair<A, B> = (A, B)`、`type Check = fn(string) -> bool`）。これは同じ型の別名（エイリアス）なので、`Pair<int, string>` は `(int, string)` そのものです。

## ファイルの値

ファイルのトップレベルでは、`let` は定数、`state` はアプリの状態（[ストア](stores.md)）、`var` はパッケージの変数です。パッケージのどのコードからも読み書きでき、`pub` ならほかのパッケージからもできます（`util.hits += 1`）。var は状態ではありません。読むとその時点の値が得られ、それを表示するビューは値が変わっても更新されません（それは `state` の役目です）。キャッシュ、カウンター、プログラムの設定など、ビューに表示しないものに使います。

```asuka check
var cache: [int: int] = [:]
var lookups = 0

fn fib(n: int) -> int {
  lookups += 1
  if n < 2 { return n }
  if let v = cache[n] { return v }
  let v = fib(n - 1) + fib(n - 2)
  cache[n] = v
  return v
}
```

ファイルの値は、ほかのどのコードよりも先に作られます。パッケージの値はそれをインポートするパッケージの値より先に、それぞれの値は初期化式が読む値のあとに作られます（直接にせよ間接にせよ自分自身を読むのはエラーです）。var はローカル変数と同じくその場で変更され、`cache[n] = v` は何もコピーしません。状態と同じくメインスレッドのものなので、`spawn` のブロックと [ワーカー](async.md#ワーカー) では使えず、それを使う関数も呼べません（コンパイラーがどれかを示します）。先に読み出して、その値を渡します。`asuka dev` がアプリを再読み込みすると、ファイルの var は let と同じく初期化式から作り直されます。状態は値を保ちます。

アプリの実行中に変わるもの（状態、ファイルの var、ファイル、時計、ネットワーク、端末の設定）を何も読まずに計算されるファイルの `let` は、**ビルド時に作られます**。`asuka check`、`build`、`dev`、`test`、`run` とエディターがそれを計算し、プログラムはリテラルと同じく、作られた値を持って起動します。コンパイル済みの正規表現、リストから作った表、解析済みの日付は起動時の負担になりません。失敗する値はビルドを失敗させ、書かれた場所で知らせます（[constant-throws](../errors/constant-throws.md)）。

```asuka check
import std/regex

let word = regex.must("[a-z]+")                         // ビルドが一度だけコンパイルする
let squares = (1..10).map(n => n * n)
let byLength = ["one", "three", "five"].grouped(by: s => s.count())

fn isWord(s: string) -> bool = word.matches(s)
```

値がビルド時に作られるのは、それを作ってもアプリから見える何も変わらず、起動時に違いうるものを何も読まないときだけです。それ以外は今までどおりプログラムの起動時に作られ、何も書く必要はありません。データでない値（クロージャー、データベース、プラットフォームのオブジェクト）も起動時に作られます。

## 構造体

```asuka check
struct Message {
  id: string
  subject: string
  read: bool = false

  fn preview() -> string = subject.slice(0, 40)
}

let m = Message(id: "1", subject: "Hello")
let n = Message(id: m.id, subject: m.subject, read: true)
```

構造体は、フィールドを名前付きか順番どおりに渡して呼び出すことで作ります。デフォルト値のあるフィールドは省略できます。メソッドからはフィールドを名前でそのまま参照できます。`fn` は値を読むだけですが、`mut fn` は値を変更できます。フィールド（とその一部）に代入したり、ほかの `mut fn` を呼んだり、`self` に新しい値を代入したりできます。

```asuka check
struct Item {
  id: int
  qty: int = 1
}

struct Cart {
  items: [Item] = []

  mut fn add(i: Item) {
    if let n = items.index(x => x.id == i.id) { items[n].qty += 1 } else { items.push(i) }
  }
  mut fn clear() { self = Cart() }
  fn total() -> int {
    var sum = 0
    for i in items { sum += i.qty }
    return sum
  }
}

fn twoApples() -> int {
  var cart = Cart()
  cart.add(Item(id: 1))
  cart.add(Item(id: 1))
  return cart.total()
}
```

`mut fn` は、変更できるものに対して呼び出します。`var`、状態（コンポーネント、store、アプリのもの）、またはそれらのフィールド、要素、マップのエントリー（`carts[0].add(i)`、`order.cart.clear()`）です。`let`、引数、prop、呼び出しの戻り値に対しては呼び出せず、コンパイラーがそう指摘します。状態に対して呼び出した場合、フィールドをいくつ変更しても、その状態の一回の変更として扱われます。更新されるのは `todos[i]` を読む部分だけで、すべての行ではありません。`mut fn` は `async` にできません（`await` をまたいで途中まで変更された値が、そのあいだに動くすべてのハンドラーから見えてしまうためです。非同期の変更は store の `fn` にします）。エラーを投げることはでき、その場合も投げる前に加えた変更は残ります。`mut fn` の中で作ったクロージャーは、作った時点の `self` の値を持ち、それを変更することはできません。

構造体の本体に書いた `let` はその型の定数（`Font.title`）になり、`Font` が求められる場所ならどこでも `.title` と書けます。

構造体や列挙型の本体に書いた `static fn` は、`self` を持たない、その型の関数です。ほかの関数と同じく名前付き引数とデフォルト値を使って型に対して呼び出せ（`Money.of(dollars: 2)`）、その型が求められる場所では `.of(…)` とも書けます。

```asuka check
struct Money {
  cents: int

  static fn of(dollars: int, cents: int = 0) -> Money = Money(cents: dollars * 100 + cents)
}

let price: Money = .of(dollars: 4, cents: 50)
```

構造体は型パラメーターを取れます。型引数は作るときに推論されますが、ジェネリック関数と同じように名前の後に書くこともできます（ストアも同様です）。

```asuka check
struct Page<T> {
  items: [T]
  next: string? = none
}

let page = Page(items: [1, 2, 3])     // Page<int>
let empty = Page<string>(items: [])   // ほかに手がかりがないときは書き出す
```

ジェネリックな構造体の `static fn` は、構造体の型パラメーター、続いて自分の型パラメーターを取ります。引数から推論されるか（`Stack.of([1, 2])`）、求められている型から推論されるか（`let s: Stack<string> = .empty()`）、構造体の名前と一緒に書くか（`Stack<int>.empty()`）、関数名のあとに書きます（`Stack.empty<int>()`。構造体のものが先）。ジェネリックな構造体の `let` は、どの型で作っても共通の 1 つの定数なので、その型に型パラメーターは使えません。使う必要がある定数（空の `Stack<T>` など）は `static fn` にします。

```asuka check
struct Stack<T> {
  items: [T] = []
  let limit = 1000

  static fn of(items: [T]) -> Stack<T> = Stack(items: items)
  static fn empty() -> Stack<T> = Stack()
}

let numbers = Stack.of([1, 2, 3])       // Stack<int>
let names: Stack<string> = .empty()     // 求められている型から
let flags = Stack.empty<bool>()         // 書き出す
let most = Stack.limit
```

`match` と `if let` では、構造体パターンで構造体のフィールドを名前でマッチさせられます。`y` とだけ書くとフィールド `y` を束縛し、`y: py` なら `py` という名前で束縛し、`x: 0` は値にマッチします。書かなかったフィールドは何にでもマッチします。パターンは入れ子にできます。

```asuka
match line {
  Line(from: Point(x: 0, y: 0), dashed: true) => "dashed, from the origin"
  Line(from: Point(x: 0, y), to) => "from {y} on the y axis to {to.x}"
  Line(dashed) => "a line"
}
```

構造体と列挙型は、メソッドから演算子を得ます。`fn add(o: T) -> R`（または `plus`）は `a + b` に、`fn sub(o: T) -> R`（または `minus`）は `a - b` に、`fn mul(o: T) -> R`（または `times`）は `a * b` に、`fn div(o: T) -> R`（または `quo`）は `a / b` に、`fn rem(o: T) -> R` は `a % b` に、`fn pow(o: T) -> R` は `a ** b` に、`fn neg() -> R` は `-a` に、`fn compare(o: T) -> int`（負、ゼロ、正）は `<`、`<=`、`>`、`>=` になり、`sorted()` や `T: Comparable` にも使われます（[関数](functions.md#インターフェースとジェネリクス)を参照）。`T` は値そのものと違う型でもかまいません（`Money * int`）。名前が二つある演算子では、それぞれのメソッドが別の `T` を受け取ります。`Decimal` の `mul(o: Decimal)` と `times(n: int)` が、`price * rate` と `price * 3` になります。逆の順序（`3 * price`）は導かれません。メソッドが `a` と同じ型を返すなら、`a += b` はこれらのメソッドによる `a = a + b` で（`-=`、`*=`、`/=`、`%=`、`**=` も同じ）、変数、状態、フィールド、要素に使えます（状態の変更は一度だけです）。`std/time` の `Time` が `Duration` を足し、別の `Time` を引けるのはこのためです。

```asuka check
struct Money {
  cents: int

  fn add(o: Money) -> Money = Money(cents: cents + o.cents)
  fn times(n: int) -> Money = Money(cents: cents * n)
  fn neg() -> Money = Money(cents: -cents)
  fn compare(o: Money) -> int = cents - o.cents
}

let total = Money(cents: 250) + Money(cents: 99) * 2
let over = total > Money(cents: 300)
let refund = -total

fn withTip(bill: Money) -> Money {
  var paid = bill
  paid += Money(cents: 100)
  return paid
}
```

構造体がフィールドごとに順序づけられることはありません。その順序が何を意味するかは、`compare` が決めます。

## 等しさ、ハッシュ、テキスト、JSON

構造体は、フィールドによって等しいかを比べ（`==`）、マップのキーとしてハッシュし、出力し、JSON に書かれます。列挙型はケースとペイロードによります。型は、`compare` が `<` になるのと同じく、言語が呼ぶメソッドでこれを変えられます。

| メソッド | 呼ぶもの |
|---|---|
| `fn equals(other: T) -> bool` | `==` と `!=`、マップのキー、セットの要素、`contains`、配列の `==` |
| `fn hash() -> int` | マップのキーとセットの要素。等しい値は同じハッシュになるので、自分の `equals` を持つ型は自分の `hash` も持ちます（`hashOf(x)` は値のハッシュで、組み合わせるのに使います） |
| `fn description() -> string` | 補間、`print`、スナップショット |
| `fn toJSON() -> J` | `json.encode`、そしてその値を含む値のテキスト。`J` は JSON で表せる任意の型です |
| `static fn fromJSON(json: J) throws -> T` | `json.decode`。投げたエラーがデコードのエラーになります |

```asuka check
import std/json

struct Tag {
  name: string
  color: string = "gray"

  fn equals(other: Tag) -> bool = name.lower() == other.name.lower()
  fn hash() -> int = hashOf(name.lower())
  fn description() -> string = "#{name}"
  fn toJSON() -> string = name
  static fn fromJSON(json: string) throws -> Tag = Tag(name: json)
}

let same = Tag(name: "Work") == Tag(name: "work", color: "red")  // true
let label = "{Tag(name: "home")}"                                 // #home
let text = json.encode([Tag(name: "a")])                          // ["a"]
```

これらは値がどこにあっても使われます。配列、マップ、ほかの構造体の中でもそうです。これで、フィールドの意味で等しい型（大文字小文字を区別しない名前、順序を問わない集合）をマップのキーにでき、関数（順序など）を持つ型も、持っている中身で比較、ハッシュ、JSON 化できます。ジェネリックな型は、そのパッケージの拡張でこれらを与え、型引数が拡張の制約（`Equatable`、`Hashable`、`Comparable`）を満たす型にだけ効きます。std/collections の `Heap<T>` は、`T` が Hashable なら比較でき、Comparable なら JSON から読めます。これらは `async`、`mut`、private にはできず、ペイロードのない列挙型が持てるのは自分の `description` だけです（等しさと書き出しはケースによります）。シグネチャーが言語の呼ぶものと違えば、コンパイラーが知らせます（[special-method](../errors/special-method.md)）。

## 非公開の宣言

`private` は宣言をそのファイルだけのものにします。ファイルの `fn`、`let`、`var`、struct、enum、interface、type、そして構造体や列挙型のフィールド、メソッド、`static fn`、定数に付けられます。そのファイルのコード（その型のメソッド、関数、拡張）からはほかと同じように使えますが、ほかのファイルからは名前で参照できません。例外はパッケージのテストファイル（`name_test.asuka`）で、内部をテストするために使えます。`pub` を付けないものはパッケージのもの、`private` を付けたものはファイルのものです。

```asuka check
pub struct Counter {
  private hits: [string: int] = [:]

  mut fn add(word: string) { hits[word, default: 0] += 1 }
  fn top() -> string? = best(hits)
}

private fn best(counts: [string: int]) -> string? {
  var found: (string, int)? = none
  for (w, n) in counts {
    if found == none || n > found!.1 { found = (w, n) }
  }
  return found?.0
}
```

ほかのファイルでは、構造体は private なフィールドなしで作られるので、それぞれに既定値が要ります（`Counter()`）。既定値のない private なフィールドを持つ構造体は、そのファイルの中でだけ、つまり static fn で作られ、それらが構造体の規則（`Decimal` の係数に末尾のゼロがないことなど）を守ります。private なメソッドは演算子（`add`、`compare`）にならず、型にインターフェイスを与えることもありません。それらはどこからでも使われるからです。

## 拡張

`extend` は、型にメソッド、`mut fn`、`static fn`、定数を追加します。対象は組み込みの型（`string`、`int`、`[T]`、`[K: V]`、`Set<T>`、`Color`、`Duration`）でも、同じパッケージの型でも、ほかのパッケージの型でもかまいません。

```asuka check
extend string {
  fn slug() -> string = lower().fields().joined(separator: "-")
}

extend Color {
  let brand = #7c3aed
  let brandSoft = #7c3aed.opacity(0.15)
}

extend<T: Comparable> [T] {
  fn median() -> T? = if isEmpty() { none } else { sorted()[count() / 2] }
}

component Title {
  prop text: string
  Text(text.slug()) { color: .brand }
}
```

拡張のメソッドからは、その型自身のメソッドと同じように値が見えます。フィールドを参照でき、メソッドも名前だけで呼び出せます（`lower()` は `self.lower()` のことです）。その型の定数は、型自身の定数と同じく、その型が求められる場所ならどこでも `.name` と書け、`Color.brand` とも書けます。`static fn` も同様です。拡張はフィールドも状態も追加できず、追加する名前を型自身のメンバーと同じにすることもできません。型のレイアウトとメンバーは、あくまで型の宣言が決めます。ジェネリックな拡張は、型パラメーターを `extend` の後に書きます（`extend<K: Hashable, V> [K: V]`）。

拡張が追加したものは、そのパッケージの中で見え、`pub` なメンバーはそのパッケージをインポートしたパッケージからも見えます。それ以外からは見えません。そのため、依存先のパッケージがあなたのコードの `x.trim()` の意味を変えてしまうことはありません。見えている二つの拡張が同じ型に同じ名前を追加している場合は、それを使った場所でエラーになり、両方のパッケージが示されます。

型は、見えている拡張が与えたものによってインターフェースを持つこともできます。`extend Money { fn area() -> float … }` によって `Money` は `Shape` になります。`extend Money: Shape { … }` と書けばそれを明示でき、コンパイラーは `struct Money: Shape` と同じように確認します。ほかのパッケージのペイロードのない列挙型にインターフェースを持たせるには、この書き方を使います。一つのプログラムの中で、型が持てる同じ名前のメソッドは一つだけです。二つのパッケージの拡張が同じ型に同じメソッドを与え、どちらもそれをインターフェースの実装にしている場合はエラーになります。

## 列挙型

```asuka
enum Filter {
  all
  unread
  from(Person)

  fn matches(m: Message) -> bool = match self {
    .all => true
    .unread => !m.read
    .from(p) => m.from == p
  }
}

let f: Filter = .unread
```

列挙型の `mut fn` も値を変更できます。多くの場合は `self` に代入します。

```asuka check
enum Light {
  red
  green
  yellow

  mut fn next() {
    self = match self {
      .red => .green
      .green => .yellow
      .yellow => .red
    }
  }
}
```

型がわかっている場所では、ケースを `.name` と書きます。`match` はすべてのケースを網羅しなければなりません（または `_ =>` で終えます）。パターンでは、ケースの値を束縛したり（`.from(p)`。ラベルでも書けます：`.server(code: c)`）、リテラルにマッチさせたり（`0`、`"x"`）、複数のケースをまとめたり（`.a | .b`）、入れ子にしたり（`.from(Person(vip: true))`）、ガードを付けたり（`.from(p) if p.vip =>`）できます。`match` がすべての値を網羅しているかを調べるとき、コンパイラーは入れ子のパターンの中までたどり、足りないものをパターンの形で示します（`match doesn't cover .key(_, false)`）。ケースのラベル付きの値のうち、ゼロ値（`false`、`0`、`""`、空の配列やマップ、`none`、列挙型の最初のケース）があるものは、作るときに省略できます。`.button(title: "Copy", run: copy)` は `Action.button` の `icon`、`role`、`disabled`、`checked` を省略しています。

ケースの値には、その列挙型自身も持たせられます。そのため、列挙型で木構造を表せます。

```asuka check
enum Expr {
  num(int)
  add(Expr, Expr)

  fn eval() -> int = match self {
    .num(n) => n
    .add(a, b) => a.eval() + b.eval()
  }
}
```
