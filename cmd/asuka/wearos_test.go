package main

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/asuka/lang/target"
)

// A Wear OS build's manifest is a standalone watch app's: the watch
// required (Google Play offers it to watches alone), standalone (it runs
// without a phone), Wear OS 3 at least; a phone build's has none of it.
func TestWearManifest(t *testing.T) {
	c := &appConfig{Name: "Counter", ID: "dev.asuka.counter", Icon: "icon.png"}
	phone := c.androidManifest(false)
	for _, s := range []string{"android.hardware.type.watch", "com.google.android.wearable.standalone"} {
		if strings.Contains(phone, s) {
			t.Errorf("a phone app's manifest has %s", s)
		}
	}
	if slices.Contains(c.gradleProps(), "-PasukaMinSdk="+wearMinAPI) {
		t.Error("a phone build is Wear OS 3's")
	}
	c.forWear()
	m := c.androidManifest(false)
	if err := xml.Unmarshal([]byte(m), new(struct{})); err != nil {
		t.Fatalf("the manifest isn't XML: %v\n%s", err, m)
	}
	for _, s := range []string{
		`<uses-feature android:name="android.hardware.type.watch" />`,
		`<meta-data android:name="com.google.android.wearable.standalone" android:value="true" />`,
	} {
		if !strings.Contains(m, s) {
			t.Errorf("the watch app's manifest lacks %s:\n%s", s, m)
		}
	}
	app := strings.Index(m, "<application")
	if strings.Index(m, "android.hardware.type.watch") > app {
		t.Error("the watch's uses-feature is after <application>")
	}
	if strings.Index(m, "wearable.standalone") < app {
		t.Error("standalone isn't the application's meta-data")
	}
	// A TV's launcher too is a phone build's alone.
	c.TV.Android = true
	c.forWear()
	if strings.Contains(c.androidManifest(false), "LEANBACK_LAUNCHER") {
		t.Error("a watch app is a TV's")
	}
	// Wear OS 3 (API 30), and the host's Wear module.
	c.androidFeatures(&asukaApp{cfg: c, proj: nil}, false)
	props := c.gradleProps()
	if !slices.Contains(props, "-PasukaMinSdk=30") {
		t.Errorf("props %v: no minSdk 30", props)
	}
	if !slices.Contains(c.androidModules, "wear") || !strings.Contains(props[0], "wear") {
		t.Errorf("modules %v, props %v: no asuka-wear", c.androidModules, props)
	}
}

// What a watch has none of goes, each said once: the share sheet's
// target, the launcher's shortcuts, home screen widgets (a kind's watch
// sizes stay: they're its complications and tiles).
func TestForWear(t *testing.T) {
	c := &appConfig{
		Shortcuts: []shortcutConfig{{}},
		Widgets: []widgetConfig{
			{Kind: "steps", Name: "Steps", Sizes: []string{"small", "circular", "rectangular", "corner"}},
			{Kind: "photo", Name: "Photo", Sizes: []string{"small", "medium"}},
		},
	}
	c.ShareTarget.on = true
	c.forWear()
	if !c.wear || c.ShareTarget.on || len(c.Shortcuts) != 0 {
		t.Errorf("wear %v, share target %v, shortcuts %v", c.wear, c.ShareTarget.on, c.Shortcuts)
	}
	if len(c.Widgets) != 1 || c.Widgets[0].Kind != "steps" || !slices.Equal(c.Widgets[0].Sizes, []string{"circular", "rectangular", "corner"}) {
		t.Errorf("widgets %+v", c.Widgets)
	}
	if !c.tvToldDropped {
		t.Error("not told")
	}
	// No home screen widget receivers: a watch has none.
	if c.androidWidgets() != nil || strings.Contains(c.androidManifest(false), "APPWIDGET_UPDATE") {
		t.Error("a watch app has home screen widgets")
	}
}

// A kind's watch sizes are its complication types; a rectangular one is
// a tile too. The manifest declares each kind's data source and tile, the
// Kotlin names them, the resources say their names.
func TestWearWidgets(t *testing.T) {
	for _, c := range []struct {
		sizes []string
		want  string
	}{
		{[]string{"circular"}, "SHORT_TEXT,RANGED_VALUE,MONOCHROMATIC_IMAGE"},
		{[]string{"corner"}, "SHORT_TEXT,RANGED_VALUE"},
		{[]string{"inline"}, "SHORT_TEXT"},
		{[]string{"rectangular"}, "LONG_TEXT,RANGED_VALUE"},
		{[]string{"rectangular", "circular", "inline"}, "SHORT_TEXT,LONG_TEXT,RANGED_VALUE,MONOCHROMATIC_IMAGE"},
	} {
		if got := strings.Join(wearComplicationTypes(c.sizes), ","); got != c.want {
			t.Errorf("%v: %s, want %s", c.sizes, got, c.want)
		}
	}
	c := &appConfig{Name: "Counter", Icon: "icon.png", Widgets: []widgetConfig{
		{Kind: "steps", Name: "Steps & more", Description: "Today's steps", Sizes: []string{"circular", "rectangular"}},
		{Kind: "ring", Name: "Ring", Sizes: []string{"corner"}},
	}}
	if c.wearServices() != "" {
		t.Error("a phone build's services")
	}
	c.forWear()
	m := c.androidManifest(false)
	if err := xml.Unmarshal([]byte(m), new(struct{})); err != nil {
		t.Fatalf("the manifest isn't XML: %v\n%s", err, m)
	}
	for _, s := range []string{
		`android:name="dev.asuka.app.wear.AsukaComplication_steps"`,
		`android:name="dev.asuka.app.wear.AsukaComplication_ring"`,
		`android:name="dev.asuka.app.wear.AsukaTile_steps"`,
		`android:permission="com.google.android.wearable.permission.BIND_COMPLICATION_PROVIDER"`,
		`<action android:name="android.support.wearable.complications.ACTION_COMPLICATION_UPDATE_REQUEST" />`,
		`android:value="SHORT_TEXT,LONG_TEXT,RANGED_VALUE,MONOCHROMATIC_IMAGE"`,
		`android:value="SHORT_TEXT,RANGED_VALUE"`,
		`android:permission="com.google.android.wearable.permission.BIND_TILE_PROVIDER"`,
		`<action android:name="androidx.wear.tiles.action.BIND_TILE_PROVIDER" />`,
		`<meta-data android:name="androidx.wear.tiles.PREVIEW" android:resource="@mipmap/ic_launcher" />`,
		`<meta-data android:name="dev.asuka.widget.kind" android:value="steps" />`,
	} {
		if !strings.Contains(m, s) {
			t.Errorf("the manifest lacks %s:\n%s", s, m)
		}
	}
	if strings.Contains(m, "AsukaTile_ring") {
		t.Error("a corner kind is a tile")
	}
	k := c.wearKotlin()
	for _, s := range []string{
		"package dev.asuka.app.wear",
		`class AsukaComplication_steps : dev.asuka.wear.AsukaComplicationService("steps")`,
		`class AsukaTile_steps : dev.asuka.wear.AsukaTileService("steps")`,
		`class AsukaComplication_ring : dev.asuka.wear.AsukaComplicationService("ring")`,
	} {
		if !strings.Contains(k, s) {
			t.Errorf("the Kotlin lacks %s:\n%s", s, k)
		}
	}
	res := t.TempDir()
	if ok, err := c.wearRes(res); err != nil || !ok {
		t.Fatalf("wrote %v, %v", ok, err)
	}
	b, err := os.ReadFile(filepath.Join(res, "values", "asuka_wear.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(b, new(struct{})); err != nil {
		t.Fatalf("not XML: %v\n%s", err, b)
	}
	for _, s := range []string{`name="asuka_widget_steps_name">Steps &amp; more<`, `name="asuka_widget_steps_description">Today\&#39;s steps<`, `name="asuka_widget_ring_description">Ring<`} {
		if !strings.Contains(string(b), s) {
			t.Errorf("the strings lack %s:\n%s", s, b)
		}
	}
}

// A watch app's release goes on the Wear OS form factor's track; its
// code is Android's, its builds in a folder of their own; an AVD of a
// Wear OS system image is a watch's.
func TestWearOSPlatform(t *testing.T) {
	for in, want := range map[string]string{"internal": "wear:internal", "production": "wear:production", "wear:beta": "wear:beta"} {
		if got := wearTrack(in); got != want {
			t.Errorf("wearTrack(%q) = %q, want %q", in, got, want)
		}
	}
	if langPlatform(platformWearOS) != target.Android {
		t.Error("a Wear OS app isn't Android's code")
	}
	if !ownDist(platformWearOS) || ownDist(platformAndroid) || !otaPlatform(platformWearOS) {
		t.Error("dist/wearos, or its updates")
	}
	if !avdConfigIsWatch("avd.ini.encoding=UTF-8\ntag.id=android-wear\nhw.lcd.width=454\n") ||
		!avdConfigIsWatch("tag.ids = android-wear,google_apis\n") ||
		avdConfigIsWatch("tag.id=google_apis_playstore\n") || avdConfigIsWatch("") {
		t.Error("avdConfigIsWatch")
	}
	if err := buildWearOS(testApp(t), &buildOptions{aar: true}); err == nil || !strings.Contains(err.Error(), "--aar is Android's") {
		t.Errorf("--aar: %v", err)
	}
}

// asuka publish --platform wearos: Google Play's flags, as Android's; App
// Store Connect's refused.
func TestPublishWearOSFlags(t *testing.T) {
	for _, c := range []struct {
		args []string
		err  string
	}{
		{[]string{"-p", "wearos"}, ""},
		{[]string{"-p", "wearos", "--track", "beta", "--rollout", "0.2", "--notes", "New"}, ""},
		{[]string{"-p", "wearos", "--file", "dist/wearos/Counter.aab"}, ""},
		{[]string{"-p", "wearos", "--file", "Counter.ipa"}, "a .aab"},
		{[]string{"-p", "wearos", "--groups", "Friends"}, "--groups is for --platform ios"},
		{[]string{"-p", "wearos", "--sign", "X"}, "--sign is for --platform mac, windows or linux"},
	} {
		var o publishOptions
		fs := publishFlags(&o)
		if err := fs.parse(c.args); err != nil {
			t.Fatalf("%q: %v", c.args, err)
		}
		err := o.check(fs.set)
		if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%q: %v, want %q", c.args, err, c.err)
		}
	}
	if appStorePlatform(platformWearOS) {
		t.Error("Wear OS publishes to App Store Connect")
	}
}

// The watch app's release is on Google Play's Wear OS track, numbered
// above every build of the listing's.
func TestPublishWearOS(t *testing.T) {
	p, f := testPlay(t)
	var built int
	build, _ := fakeBuild(t, 1000, ".aab", &built)
	o := &publishOptions{track: "internal"}
	o.platform = platformWearOS
	if err := publishAndroid(p, testApp(t), o, nil, build); err != nil {
		t.Fatalf("%v\nrequests: %v", err, f.log)
	}
	if built != 13 {
		t.Errorf("built %d, want 13", built)
	}
	if f.tracks[0]["track"] != "wear:internal" {
		t.Fatalf("track %v", f.tracks[0]["track"])
	}
}

// asuka build --platform wearos: the .aab and (--apk) an .apk, signed with
// the upload key, each a standalone watch app's for Wear OS 3 and later,
// with the host's Wear module in it, and a kind's complication data
// source and tile.
func TestBuildWearOS(t *testing.T) {
	if testing.Short() {
		t.Skip("Gradle (not -short)")
	}
	tc, err := newAndroidToolchain(false)
	if err != nil {
		t.Skip(err)
	}
	if _, err := exec.LookPath("keytool"); err != nil {
		t.Skip("no keytool")
	}
	useCounter(t, "Count: ")
	dir := counterDir(t)
	os.WriteFile(filepath.Join(dir, "asuka.toml"), []byte(`name = "Counter"
id = "dev.asuka.weartest"

[[widgets]]
kind = "count"
name = "Count"
sizes = ["small", "circular", "rectangular"]
`), 0o644)
	ks := filepath.Join(dir, "upload.jks")
	if b, err := exec.Command("keytool", "-genkeypair", "-keystore", ks, "-alias", "upload", "-keyalg", "RSA", "-keysize", "2048",
		"-validity", "100", "-storepass", "secret1", "-keypass", "secret1", "-dname", "CN=Test").CombinedOutput(); err != nil {
		t.Fatalf("keytool: %v\n%s", err, b)
	}
	t.Setenv("ASUKA_KEYSTORE", ks)
	t.Setenv("ASUKA_KEY_ALIAS", "upload")
	t.Setenv("ASUKA_KEYSTORE_PASSWORD", "secret1")
	out := t.TempDir()
	if err := buildWearOS(projectApp(t, dir, nil), &buildOptions{out: out, platform: platformWearOS}); err != nil {
		t.Fatal(err)
	}
	if err := buildWearOS(projectApp(t, dir, nil), &buildOptions{out: out, platform: platformWearOS, apk: true}); err != nil {
		t.Fatal(err)
	}
	// The bundle: its manifest (protobuf, its strings plain) a watch app's.
	z, err := zip.OpenReader(filepath.Join(out, "Counter.aab"))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	var manifest []byte
	var libs []string
	for _, f := range z.File {
		if f.Name == "base/manifest/AndroidManifest.xml" {
			r, _ := f.Open()
			manifest, _ = io.ReadAll(r)
			r.Close()
		}
		if strings.HasSuffix(f.Name, "/libasuka.so") {
			libs = append(libs, f.Name)
		}
	}
	for _, s := range []string{"android.hardware.type.watch", "com.google.android.wearable.standalone", "AsukaComplication_count", "AsukaTile_count"} {
		if !strings.Contains(string(manifest), s) {
			t.Errorf("the .aab's manifest lacks %s", s)
		}
	}
	if len(libs) != 3 {
		t.Errorf("the .aab's cores: %v", libs)
	}
	// The .apk: its manifest as aapt2 reads it, and its signature.
	apk := filepath.Join(out, "Counter.apk")
	bt := latestBuildTools(t, tc)
	dump, err := exec.Command(filepath.Join(bt, "aapt2"), "dump", "badging", apk).CombinedOutput()
	if err != nil {
		t.Fatalf("aapt2: %v\n%s", err, dump)
	}
	for _, s := range []string{"package: name='dev.asuka.weartest'", "minSdkVersion:'30'", "uses-feature: name='android.hardware.type.watch'"} {
		if !strings.Contains(string(dump), s) {
			t.Errorf("the .apk's badging lacks %s:\n%s", s, dump)
		}
	}
	tree, err := exec.Command(filepath.Join(bt, "aapt2"), "dump", "xmltree", "--file", "AndroidManifest.xml", apk).CombinedOutput()
	if err != nil {
		t.Fatalf("aapt2: %v\n%s", err, tree)
	}
	for _, s := range []string{"com.google.android.wearable.standalone", "dev.asuka.app.wear.AsukaComplication_count", "dev.asuka.app.wear.AsukaTile_count", "android.permission.VIBRATE", "android.permission.WAKE_LOCK"} {
		if !strings.Contains(string(tree), s) {
			t.Errorf("the .apk's manifest lacks %s", s)
		}
	}
	if b, err := exec.Command(filepath.Join(bt, "apksigner"), "verify", "--print-certs", apk).CombinedOutput(); err != nil || !strings.Contains(string(b), "CN=Test") {
		t.Errorf("apksigner: %v\n%s", err, b)
	}
	// R8 keeps the Wear module the host makes by name.
	az, err := zip.OpenReader(apk)
	if err != nil {
		t.Fatal(err)
	}
	defer az.Close()
	kept := false
	for _, f := range az.File {
		if strings.HasPrefix(f.Name, "classes") && strings.HasSuffix(f.Name, ".dex") {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			r.Close()
			kept = kept || strings.Contains(string(b), "Ldev/asuka/wear/AsukaWearModule;")
		}
	}
	if !kept {
		t.Error("the .apk's code lacks dev.asuka.wear.AsukaWearModule")
	}
}

// latestBuildTools is the SDK's newest build-tools directory.
func latestBuildTools(t *testing.T, tc *androidToolchain) string {
	t.Helper()
	ds, _ := filepath.Glob(filepath.Join(tc.sdk, "build-tools", "*"))
	if len(ds) == 0 {
		t.Skip("no build-tools")
	}
	slices.Sort(ds)
	return ds[len(ds)-1]
}
