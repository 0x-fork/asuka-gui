# Apple Watch and Wear OS

An Asuka app runs on Apple Watch with the watch's own controls, as it
runs on a phone with the phone's: SwiftUI's buttons, toggles, sliders,
steppers, pickers and lists, navigation and alerts as watchOS draws
them, the Digital Crown scrolling what scrolls. Asuka lays the app out
as it does everywhere, so a screen written for a phone is the same
screen on the wrist, made to fit.

The same code runs on the watch. A watch app is built from the iOS
app's code, so it's `@target == .iOS` there, as on an Apple TV, and
your iOS files and branches work as they are. `environment().watch`
tells you the app is on a watch, to show less, bigger.

It runs on Wear OS watches too, from the Android app's code: see
[Wear OS](#wear-os). The sections before it are Apple Watch's.

## Running it

```sh
asuka dev --target watchos .                  # a watch simulator, reloaded on save
asuka build --target watchos --simulator .    # a release .app for the simulator
asuka build --target watchos .                # an .ipa of a watch-only app, in dist/watchos
asuka publish --target watchos .              # built and uploaded to App Store Connect, for TestFlight
```

`asuka dev --target watchos` runs the app on an Apple Watch
simulator: the one booted, else the newest Apple Watch Series, which it
makes if there's none and boots (`--device` names another). Saves
reload it with its state kept, as on a phone. Xcode installs the watch
simulator with its watchOS platform: Xcode › Settings › Components, or
`xcodebuild -downloadPlatform watchOS`. In the simulator, scroll with
the mouse's wheel or the trackpad to turn the Digital Crown.

`asuka dev` runs on the watch simulator, not on a watch: watchOS keeps
an app from opening the connection to your computer that reloading
needs. Try the app on a watch with a release build, through TestFlight.

## Building and shipping

`asuka build --target watchos` makes a watch-only app: it installs
from the watch's App Store and runs without an iPhone app (watchOS 10
and later). Its executable runs on every Apple Watch that has watchOS
10, from Series 4 on. The `.ipa` in `dist/watchos` is what App Store
Connect takes for a watch-only app: the watch app, in the small iPhone
app that only carries it, which never shows on the phone. (An app whose
iPhone app carries its watch app is built with the iPhone app's:
[With an iPhone app](#with-an-iphone-app).)

It's signed with two provisioning profiles of your team: a watchOS one
for the watch app, whose ID is the app's with `.watchkitapp`
(`dev.asuka.counter.watchkitapp`), and an iOS one for the app's own ID,
the record's in App Store Connect. Make both at developer.apple.com
(Profiles › +), with App Store distribution unless you pass
`--distribution`. `--profile`, or `asuka.toml`'s `[watch]` `profile`,
picks the watch app's ([asuka.toml](asuka-toml.md#watch)); `ios.profile`
the iPhone app's.

`asuka publish --target watchos` makes that build and uploads it to
App Store Connect, as `--target ios` does an iPhone app's
([Publishing](shipping.md#publishing)), with the same flags: `--groups`
gives it to TestFlight's groups, `--notes` says what's new, `--review`
submits it for App Review, `--no-wait` stops once it's uploaded, and
`--file` uploads an `.ipa` built before. A watch-only app is an iOS
app's record on App Store Connect (make one as for an iPhone app, with
the app's ID): its builds, versions and review are the record's iOS
platform's, and the App Store offers it on the watch alone.

The app's icon is `asuka.toml`'s `icon`, which the watch shows in a
circle: keep what matters in its middle.

## Updates of the app's code

A watch app takes updates of its code over the air between App Store
releases, as a phone's does ([Phones: updates of the app's
code](shipping.md#phones-updates-of-the-apps-code)): build it with
`asuka.toml`'s `[updates]`, and publish an update for the watch's
builds.

```sh
asuka build --target watchos --update        # in dist/watchos/updates: the update, signed, and its manifest
asuka publish --target watchos --update      # built, and uploaded where [updates] says
```

The watch's updates are its own: its builds' fingerprint is of the
watch's native side (its host, the packages built for watchOS), and
`platform/update` on the watch reads the feed's
`update-watchos-<fingerprint>.json`, so an iPhone and a watch never
take each other's update. Publish one for each platform the change is
for. The update is kept in the app's directory (Application Support),
and a launch of it that ends in its first seconds twice in a row goes
back to the build's code, as on a phone.

## With an iPhone app

An app that has both, an iPhone app and its watch app, says so in
`asuka.toml`:

```toml
[watch]
companion = true
```

`asuka build --target ios` then builds the watch app too, from the
same code, and puts it in the iPhone app's `Watch` folder: one `.ipa`,
one record in App Store Connect, and `asuka publish --target ios`
uploads both. Installing the iPhone app offers the watch app on the
paired watch, and the watch app installs from the watch's App Store on
its own too, and runs without the iPhone near. A device build signs it
with a watchOS profile for `<id>.watchkitapp` (`[watch]` `profile`, or
the best match) beside the iPhone app's; `asuka build --target
watchos --simulator` still builds the watch app alone, for its
simulator.

The two apps talk with `platform/companion` (Apple's WatchConnectivity),
the same calls on each side: on the iPhone the companion is the watch
app, on the watch the iPhone app.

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

- `companion.status()` (tracked) says whether the other app is there:
  `paired`, `installed`, and `reachable`, whether it can answer a
  message now. `available()` and `reachable()` are its short forms.
- `send(text)` sends a message to the other app, which must be
  reachable, and returns its `reply`. `queue(text)` keeps a message for
  when it next runs, delivered in order even after this app quits.
  `messages()` reads both, those that came before it was read first.
- `setContext(text)` keeps this side's latest state for the other app,
  which `context()` (tracked) has there: only the newest arrives.
- `sendFile(path, metadata:)` sends a file in the background;
  `files()` gives those that come, moved into the app's directory.

Messages are text: encode what they carry with `std/json`. On a device
without a companion (an iPad, Android, the desktops) `available()` is
false and the calls throw `CompanionError.unavailable`; tests install a
fake other app with `companion.fake()`. To try the two together on the
simulators, pair a watch simulator with an iPhone simulator (`xcrun
simctl pair <watch> <iPhone>`), boot both, and install each app's
simulator build: the iPhone app on the iPhone, and its watch app (in
the iPhone app's `Watch` folder) on the watch. The simulators carry
messages and the context, but not `queue`'s messages or `sendFile`'s
files: try those on a watch and an iPhone.

## Complications

A watch's widgets are its complications: on watch faces, and in the
Smart Stack. They're `asuka.toml`'s `widgets` in the sizes a watch has,
`circular`, `rectangular`, `inline` (the lock screen's sizes on an
iPhone) and the watch's `corner`:

```toml
[[widgets]]
kind = "steps"
name = "Steps"
description = "Today's steps"
sizes = ["small", "circular", "rectangular", "corner"]
```

The watch app fills them with `platform/widget`, as the iPhone app does
its widgets: `widget.set("steps", widget.Entry(...))` from the watch
app's code shows on the watch's faces. A `corner` shows the `symbol`
with the `value`, or a gauge of the `progress`, curved along the edge;
an app's own layout (`layout`, `sizes[.corner]`) draws in any size.
A kind with no watch size is the iPhone's alone, and `corner` the
watch's alone.

The CLI builds the watch's widget extension (WidgetKit's, `<watch app's
ID>.widgets`) into the watch app, which shares an App Group with it. A
device build signs it with a watchOS profile for
`<id>.watchkitapp.widgets` (`[watch]` `widgetProfile`, or the best
match), and both profiles need the App Groups capability.

## What the watch shows

Each element is the watch's own control where watchOS has one:

| Component | On Apple Watch |
|---|---|
| `Text`, `RichText` | SwiftUI's text, in the watch's system font at the user's text size; a rich text's styles and links' color, without its inline components |
| `Button` | the watch's button: a rounded capsule, or filled with the accent for `variant: .filled`; a `.plain` button with a `background` of its own is its label alone. No watch button is wider than the screen less its margins: one stretched across a wider column, or grown along a row, is that wide and centered where it was stretched, and its frame (what `on layout` and tests see) is the button as drawn |
| `Toggle` | the watch's switch |
| `Slider` | the watch's slider, a minus and a plus; the Digital Crown moves it while it's focused |
| `Stepper` | the watch's stepper, its value between a minus and a plus |
| `TextField` | a field that opens the watch's text input (dictation, scribble, the keyboard) |
| `Picker`, `Wheel`, `Segmented` | a wheel the Digital Crown turns |
| `DatePicker` | the watch's date and time pickers |
| `Image`, `Symbol` | the image, the SF Symbol |
| `Progress`, `ProgressRing`, `Activity` | a bar, a ring, a spinner |
| `Scroll`, `List` | scroll views the Digital Crown scrolls, their content under the title as it scrolls; a `List`'s rows on the watch's platters (`appearance: .bare`: as the app draws them). A `Ref`'s `scrollTo` and `scrollToEnd`, and a `List`'s `on scroll`, need watchOS 11 (on watchOS 10, only `scrollTo(0, 0)`, to the top) |
| `Stack` | the watch's navigation: a screen's title at the top, its back button, a swipe from the edge back |
| `Tabs` | pages the Digital Crown turns, top to bottom |
| `Sheet`, `Popover` | a sheet over the whole screen, which its close button or a swipe dismisses |
| alerts, action sheets | the watch's alert and confirmation dialog |
| a screen's bar buttons | its first one, at the top's trailing corner |

What needs a bigger screen, a pointer or a hand on the device doesn't
show: `WebView`, `Video`, `Canvas`, `Shader` and `ColorPicker` take
their space and draw nothing; a view's `effect` is left off, its
content shown as it is; menus, swipe actions, pull to refresh,
drag and drop, selecting text, pinches, rotations, tooltips, keys and
the keyboard's focus don't happen.

## Adapting to the wrist

`environment().watch` is true on Apple Watch and on Wear OS. A watch is glanced at:
show the one thing that matters, big, and leave the rest to the phone.
The safe area keeps the app clear of the watch's rounded corners (a
round watch's edge) and the time, as on a phone it keeps clear of the
notch.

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

## Packages on Apple Watch

The standard library runs on the watch, and so do the platform SDK's
packages for files, the network and data where watchOS has what they
call: `platform/fs`, `platform/http` (URLSession), `platform/sqlite` and
`platform/store`. `platform/websocket` doesn't: watchOS keeps
apps from WebSockets and other direct connections outside of audio
streaming, so it throws `unsupported` there.

Of the platform SDK's others, those whose services the watch has are
built for it: `platform/device` (its info, the wrist's haptics, `openURL`),
`secure`, `biometric`, `health`, `location`, `audio`, `speech`,
`nowplaying`, `network`, `purchase`, `appleauth`, `notify`, `push`,
`crash`, `widget` (complications) and `companion`. [On Apple
Watch](device.md#on-apple-watch) says where each differs from an
iPhone's. The rest throw `unsupported` there, as on any platform that
lacks what they wrap: check `environment().watch` and do without.

## Platform packages on watchOS

A platform package's Swift is built for watchOS when its `Package.swift`
names watchOS among its platforms (or names none):

```swift
platforms: [.iOS("16.0"), .watchOS("10.0"), .macOS("11.0")],
```

One that doesn't is left out of the watch's build, and its module
throws `unsupported` there ([Platform packages](native.md#ios-and-macos-swift)).
Its Swift uses `#if os(watchOS)` where the watch differs: the watch has
no UIKit views, so a package's view (`//asuka:view`) gives a SwiftUI
view (`AnyView`) there, and colors are SwiftUI's. `watchOS.entitlements`
beside `Package.swift` holds what it needs of a watch app.

## Wear OS

The same app runs on Wear OS watches (Wear OS 3 and later): the Android
host, built for a watch, with Android's views styled as Wear OS draws
its own. The app's code is the Android app's, so it's `@target ==
.android` there and your Android files and branches work as they are;
`environment().watch` is true, as on Apple Watch.

### Running and building on Wear OS

```sh
asuka dev --target wearos .              # a Wear OS emulator or watch, reloaded on save
asuka build --target wearos .            # an .aab in dist/wearos, for Google Play
asuka build --target wearos --apk .      # an .apk instead, to install with adb install
asuka publish --target wearos .          # built and uploaded to Google Play's Wear OS track
```

`asuka dev --target wearos` runs the app on a watch adb reaches (a
watch over Wi-Fi debugging), else on a Wear OS emulator it starts: make
one in Android Studio's Device Manager (a Wear OS device, round or
square, and a Wear OS system image). `--device` names another. Saves
reload it with its state kept, as on a phone. In the emulator, its
extended controls' Rotary input turns the crown.

`asuka build --target wearos` makes a standalone watch app: it
installs from the watch's Play Store and runs without a phone, and
Google Play offers it to watches alone. It's signed with the upload key,
as an Android build is (`asuka.toml`'s `[android]` `keystore` and
`keyAlias`, and `ASUKA_KEYSTORE_PASSWORD`). Its app ID is the app's, the
Android phone app's too: Google Play keeps both in one listing. Add Wear
OS to the listing in the Play Console (Advanced settings › Form
factors) before the first upload. `asuka publish --target wearos`
uploads the build to the Wear OS form factor's track, `wear:` and
`--track`'s name (`wear:internal` by default), with a version code above
every build of the listing, the phone's too, so the two never take each
other's.

A watch's over-the-air updates are its own, as Apple Watch's are:
`asuka build --target wearos --update` writes them in
`dist/wearos/updates`, and `platform/update` on the watch reads the
feed's `update-wearos-<fingerprint>.json`.

What a watch has none of goes, said once as it builds: the share
sheet's target (`shareTarget`), the launcher's `shortcuts`, home screen
widgets (a watch's widgets are its complications and tiles), a TV's
launcher.

### What a Wear OS watch shows

An app that sets no style looks like a Wear OS app: dark, on black, in
Wear's type scale and colors, the time at the top of the screen.

| Component | On Wear OS |
|---|---|
| `Text`, `RichText` | Android's text, in Wear OS's type scale at the user's text size |
| `Button` | Wear's pill-shaped button, 52dp tall: a tonal one, or filled with the primary color for `variant: .filled` |
| `Toggle`, `Slider`, `Stepper`, `Picker`, `Wheel`, `Segmented`, `DatePicker` | Material's controls in Wear's colors; the crown moves the `Slider`, `Wheel`, `Picker` or `Segmented` touched last |
| `TextField` | a field that opens the watch's keyboard and voice input |
| `Scroll`, `List` | scroll views the crown or the bezel scrolls, their content going to the screen's round bottom edge; a `List`'s rows on Wear's platters (`appearance: .bare`: as the app draws them), shrinking and fading as they near the top and bottom edges, as Wear's own lists do |
| `Stack` | a screen's title under the time, its first bar button under the title; a swipe from the left edge goes back (on the first screen, the system's swipe closes the app) |
| `Tabs` | pages side by side, swiped between, with Wear's page dots; the crown turns them on a page with nothing to scroll |
| `Sheet`, `Popover` | a sheet over the whole screen, which a swipe dismisses |
| `WebView` | its space, empty: Wear OS has no WebView |

### The round screen

On a round watch the safe area is the square inside the circle (14.6%
of the screen in from each edge, Wear's guidance), and a stack's screens
leave Wear's screen margin at each side (5.2% of the screen): what a
screen shows clears the round edge where it's widest, and a `List`'s
platters reach that margin. Put what must show whole, away from the
edge, in a `SafeArea`.

### Complications and tiles

The widgets' watch sizes are Wear OS's complications, as they're Apple
Watch's: each kind with a `circular`, `corner`, `inline` or
`rectangular` size is a complication data source the watch faces' pickers
list by its `name`. `widget.set` fills it, as it does a phone's widget,
and the face draws the entry in its own style: a `circular` kind as a
short text (the `value`, with the `title`), a gauge of the `progress`
(with `showProgress`) or the `symbol`; a `corner` as a short text or a
gauge; `inline` as a short text; `rectangular` as a long text (the
`value` and the `body`). An entry with an `until` shows the time left,
which the face counts down. A kind's entries are a timeline: each shows
from its time, without the app running.

A `rectangular` kind is a tile too, as it's in Apple Watch's Smart
Stack: the tiles beside the watch face show its entry, its `title` at
the top, its `symbol`, `value` and `body` in the middle, its `progress` a
ring around the screen's edge, its `caption` at the bottom. A tap opens
the app with the entry's `url`.

### Always on

As the wrist goes down, the app stays on the watch's always-on screen,
dimmed and in gray, as Wear OS apps' ambient screens are, and what
changes still shows (the watch wakes the app each minute). A screen that
needs it moves the app a few pixels each minute against burn-in. The
app isn't told, as on Apple Watch.

### Haptics

`device.haptic` plays the watch's own effects on its vibrator: a tick
for `.selection`, a click for the impacts, a rising double tap for
`.success`, two strong taps for `.warning` and three for `.error`,
whatever the watch's touch feedback setting.

### What Wear OS doesn't have of Apple Watch's

- `platform/companion` is Apple's WatchConnectivity: on Wear OS
  `available()` is false and its calls throw `unsupported`. Talk to the
  phone app through your server, with `platform/http` or `platform/websocket`.
- `platform/health` is Health Connect, which is a phone's: on a watch
  `health.available()` is false. Asuka has no workout session on either
  watch (Apple's HKWorkoutSession, Wear OS's Health Services).
- A complication or tile shows the entry's fields: an app's own widget
  `layout` (and `sizes`) is drawn on Apple Watch and a phone, not on
  Wear OS, whose watch faces draw complications themselves. A kind's
  `params` aren't offered: its complications and tiles show the entries
  set without a configuration.
- `WebView` draws nothing, as on Apple Watch.

Unlike Apple Watch, `asuka dev` runs on a Wear OS watch itself, over adb.
