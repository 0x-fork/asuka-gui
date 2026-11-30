package linux_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The Flatpak asuka build makes (--package flatpak) where flatpak-builder
// is: examples/counter built into a bundle on the GNOME runtime,
// flatpak install --user installs it, its desktop file, icon and
// metainfo exported; it runs in the sandbox (Add tapped, the count read
// back from its dump, written where the test let it write); flatpak
// uninstall takes it away. It needs flatpak and flatpak-builder, and the
// GNOME runtime and SDK (downloaded from Flathub the first time: set
// ASUKA_TEST_FLATPAK=1 to let it), and a bubblewrap that runs (a
// container: --privileged).
func TestFlatpak(t *testing.T) {
	onLinux(t)
	for _, tool := range []string{"flatpak", "flatpak-builder"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s isn't installed", tool)
		}
	}
	fa := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	const rt = "50"
	if exec.Command("flatpak", "info", "org.gnome.Sdk/"+fa+"/"+rt).Run() != nil && os.Getenv("ASUKA_TEST_FLATPAK") == "" {
		t.Skip("the GNOME " + rt + " runtime and SDK aren't installed: ASUKA_TEST_FLATPAK=1 lets the test download them from Flathub")
	}
	const id = "dev.asuka.counter"
	if exec.Command("flatpak", "info", "--user", id).Run() == nil {
		t.Skipf("%s is installed already: flatpak uninstall --user %s", id, id)
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "dist")
	build := exec.Command("go", "run", "./cmd/asuka", "build", "--platform", "linux", "--package", "flatpak", "-o", out, "examples/counter")
	build.Dir = root
	b, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("asuka build: %v\n%s", err, b)
	}
	bundle := filepath.Join(out, "linux-"+runtime.GOARCH, "counter-1.0.0-linux-"+runtime.GOARCH+".flatpak")
	if _, err := os.Stat(bundle); err != nil {
		t.Fatalf("no bundle: %v\n%s", err, b)
	}
	flatpak := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		b, err := exec.CommandContext(ctx, "flatpak", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("flatpak %s: %v\n%s", strings.Join(args, " "), err, b)
		}
		return string(b)
	}
	flatpak("install", "--user", "--noninteractive", "--bundle", bundle)
	defer exec.Command("flatpak", "uninstall", "--user", "--noninteractive", id).Run()

	// What the installation has of it: the runtime it runs on, its
	// permissions, its exports.
	info := flatpak("info", "--user", "--show-metadata", id)
	for _, want := range []string{"name=" + id, "runtime=org.gnome.Platform/" + fa + "/" + rt, "command=counter", "sockets=", "wayland", "fallback-x11", "shared=", "network", "ipc", "devices=dri"} {
		if !strings.Contains(info, want) {
			t.Errorf("its metadata has no %q:\n%s", want, info)
		}
	}
	home, _ := os.UserHomeDir()
	exports := filepath.Join(home, ".local", "share", "flatpak", "exports", "share")
	if d := os.Getenv("FLATPAK_USER_DIR"); d != "" {
		exports = filepath.Join(d, "exports", "share")
	}
	for _, f := range []string{"applications/" + id + ".desktop", "icons/hicolor/256x256/apps/" + id + ".png", "icons/hicolor/512x512/apps/" + id + ".png"} {
		if _, err := os.Stat(filepath.Join(exports, f)); err != nil {
			t.Errorf("not exported: %s", f)
		}
	}
	// Its metainfo, in the app, where the software centers' AppStream
	// data is made of.
	loc := strings.TrimSpace(flatpak("info", "--user", "--show-location", id))
	if _, err := os.Stat(filepath.Join(loc, "files", "share", "metainfo", id+".metainfo.xml")); err != nil {
		t.Errorf("no metainfo in the app: %v", err)
	}
	if d, err := os.ReadFile(filepath.Join(exports, "applications", id+".desktop")); err != nil || !strings.Contains(string(d), "Exec=") || !strings.Contains(string(d), "flatpak run") {
		t.Errorf("the exported desktop file: %v\n%s", err, d)
	}

	// The app, in the sandbox: Add tapped, its window dumped where it may
	// write.
	run := filepath.Join(dir, "run")
	os.MkdirAll(run, 0o755)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, "flatpak", "run", "--user", "--filesystem="+run, "--env=ASUKA_SCRIPT=tap:Add", "--env=ASUKA_DUMP=1",
		"--env=ASUKA_SNAPSHOT="+filepath.Join(run, "end.png"), "--env=GSETTINGS_BACKEND=memory", id)
	var log bytes.Buffer
	c.Stdout, c.Stderr = &log, &log
	if err := c.Run(); err != nil {
		t.Fatalf("flatpak run: %v\n%s", err, log.String())
	}
	dump, err := os.ReadFile(filepath.Join(run, "end.png.txt"))
	if err != nil {
		t.Fatalf("no dump: %v\n%s", err, log.String())
	}
	shows(t, string(dump), "in the sandbox, after a tap", []string{"Count: 1"})
	if st, err := os.Stat(filepath.Join(run, "end.png")); err != nil || st.Size() == 0 {
		t.Errorf("no snapshot: %v", err)
	}

	flatpak("uninstall", "--user", "--noninteractive", id)
	if exec.Command("flatpak", "info", "--user", id).Run() == nil {
		t.Error("still installed")
	}
}
