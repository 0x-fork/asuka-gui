package main

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// What Flathub reads of the metainfo beyond the rest: the screenshots,
// the first the default, and the banner's color (the accent).
func TestMetainfoFlathub(t *testing.T) {
	app := linuxTestApp(t, "id = \"com.example.notes\"\naccent = \"#3366ff\"\n[linux]\nscreenshots = [\"https://example.com/a.png\", \"https://example.com/b&c.png\"]\n")
	m := metainfo(app, true, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	for _, want := range []string{
		"<screenshots>\n    <screenshot type=\"default\">\n      <image>https://example.com/a.png</image>\n    </screenshot>\n    <screenshot>\n      <image>https://example.com/b&amp;c.png</image>",
		"<branding>\n    <color type=\"primary\" scheme_preference=\"light\">#3366ff</color>\n  </branding>",
		"<launchable type=\"desktop-id\">com.example.notes.desktop</launchable>",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("no %q in\n%s", want, m)
		}
	}
	if m := metainfo(linuxTestApp(t, `id = "com.example.notes"`), true, time.Now()); strings.Contains(m, "<screenshots>") || strings.Contains(m, "<branding>") {
		t.Errorf("screenshots or branding of none:\n%s", m)
	}
}

// The bundle needs flatpak-builder, on Linux, for its own architecture:
// elsewhere the build says why and makes the manifest alone.
func TestFlatpakWhyNot(t *testing.T) {
	if flatpakArch("arm64") != "aarch64" || flatpakArch("amd64") != "x86_64" {
		t.Error("flatpakArch")
	}
	if runtime.GOOS != "linux" {
		if why := flatpakWhyNot("amd64"); !strings.Contains(why, "Linux") {
			t.Errorf("off Linux: %q", why)
		}
		return
	}
	other := "amd64"
	if runtime.GOARCH == "amd64" {
		other = "arm64"
	}
	if why := flatpakWhyNot(other); why == "" {
		t.Errorf("a bundle for %s on %s", other, runtime.GOARCH)
	}
}
