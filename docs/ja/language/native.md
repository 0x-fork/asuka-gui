# プラットフォームのコード

ターゲット自身のコードにしかできないことは、プラットフォームパッケージに入れます。Asuka で宣言し、各ターゲットの言語で実装します。

```asuka
pub platform interface Haptics {
  fn impact(style: Feedback)
}

pub platform component MapView(region: Region) {
  prop pins: [Pin] = []
  event regionChanged(region: Region)
}
```

モジュールを作ることも呼び出すことも失敗する可能性がある（ターゲットにコードがないかもしれない）ので、どちらにも `try` を付けます（`let h = try Haptics()`、`try h.impact(.light)`）。`asuka platform generate` は、各ターゲットが実装する Swift、Kotlin、JavaScript、C とのグルーコードを生成します。詳しくは[プラットフォームパッケージ](../native.md)を参照してください。

`platform` がキーワードになるのは、`fn`、`async`、`interface`、`component`、`(` の前だけです。ほかの場所では普通の名前で、`import platform/camera` もほかと同じ import です。

C は直接呼び出せます。`extern` 宣言では、C の関数が何を受け取り何を返すかを C の型で書きます。Asuka からは、それぞれが Asuka 自身の型に見えます（`Int32` は `int`、`CString` は `string`）。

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

`extern type` は C が渡すポインターで、最後の参照がなくなると release で解放されます。`extern struct` は値渡しで受け渡しされ、C に渡した関数はコールバックになります。アプリがコンパイルしてリンクする C は、`asuka.toml` の `[c]` に書きます。詳しくは [Asuka から C を呼び出す](../c.md)を参照してください。

これらのどれか（`platform interface` や `platform component`、`extern` 宣言、`[c]`）を宣言するパッケージや、そうしたパッケージを import するパッケージは、プラットフォームパッケージです。それ以外のパッケージは純粋です（[パッケージ](../packages.md#純粋なパッケージとプラットフォームパッケージ)）。
