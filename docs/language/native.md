# Platform code

What only a target's own code can do goes in a platform package,
declared in Asuka and implemented in each target's own language:

```asuka
pub platform interface Haptics {
  fn impact(style: Feedback)
}

pub platform component MapView(region: Region) {
  prop pins: [Pin] = []
  event regionChanged(region: Region)
}
```

Making a module and calling it may fail (a target may have no code
for it), so both take `try`: `let h = try Haptics()`, `try
h.impact(.light)`. `asuka platform generate` writes the glue to the
Swift, Kotlin, JavaScript and C each target implements. See [Platform
packages](../native.md).

`platform` is a keyword only before `fn`, `async`, `interface`,
`component` or `(`; elsewhere it's a name, and `import platform/camera`
is an import as any other.

C is called directly. `extern` declarations say what a C function
takes and gives back, in C's types, and Asuka sees each as one of its
own (an `Int32` is an `int`, a `CString` a `string`):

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

An `extern type` is a pointer C gives, freed by its release as the last
reference goes; an `extern struct` crosses by value; a function passed
to C is a callback. `asuka.toml`'s `[c]` says what C the app compiles
and links. See [C from Asuka](../c.md).

A package that declares any of these (a `platform interface` or
`platform component`, an `extern` declaration, `[c]`), or imports a
package that does, is a platform package; every other package is pure
([Packages](../packages.md#pure-packages-and-platform-packages)).
