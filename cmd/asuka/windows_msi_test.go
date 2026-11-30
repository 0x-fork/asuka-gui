package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/asuka/internal/appconfig"
	"github.com/egoist/asuka/internal/distpkg"
)

func msiTestApp(t *testing.T, extra string) *asukaApp {
	dir := appWithCatalogs(t, "name = \"Notes\"\nid = \"com.example.notes\"\nversion = \"1.2.0\"\nbuild = 3\nscheme = \"notes\"\n"+
		"[[fileTypes]]\nname = \"Notes Document\"\nextensions = [\"note\"]\n"+
		"[[fileTypes]]\nname = \"Markdown\"\nextensions = [\"md\"]\nrole = \"viewer\"\n"+
		"[windows]\npublisher = \"Example Inc.\"\nhomepage = \"https://example.com\"\n"+extra, nil)
	c, err := loadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	return &asukaApp{name: "notes", dir: dir, bundleID: c.ID, cfg: c}
}

// The MSI's upgrade code: the same for the app's ID in every build,
// asuka.toml's when it says one.
func TestMSIUpgradeCode(t *testing.T) {
	a, err := msiUpgradeCode(msiTestApp(t, ""))
	if err != nil || !distpkg.ValidGUID(a) {
		t.Fatalf("%q %v", a, err)
	}
	if b, _ := msiUpgradeCode(msiTestApp(t, "")); a != b {
		t.Errorf("another build's upgrade code %s, %s", b, a)
	}
	if c, err := msiUpgradeCode(msiTestApp(t, "upgradeCode = \"0a1b2c3d-1111-2222-3333-444455556666\"\n")); err != nil || c != "{0A1B2C3D-1111-2222-3333-444455556666}" {
		t.Errorf("asuka.toml's: %q %v", c, err)
	}
	if _, err := msiUpgradeCode(msiTestApp(t, "upgradeCode = \"nope\"\n")); err == nil || !strings.Contains(err.Error(), "windows.upgradeCode") {
		t.Errorf("a bad one: %v", err)
	}
}

// What the MSI registers for the machine: the URL scheme, a ProgID a
// file type with its extensions' OpenWithProgids (the app's own type its
// extension's default), the toasts' activator; each app-owned key taken
// away whole with it.
func TestMSIRegistry(t *testing.T) {
	app := msiTestApp(t, "")
	reg := msiRegistry(app, "Notes.exe")
	has := func(key, name, value string) bool {
		for _, r := range reg {
			if !r.Remove && r.Key == key && r.Name == name && r.Value == value {
				return true
			}
		}
		return false
	}
	removed := func(key string) bool {
		for _, r := range reg {
			if r.Remove && r.Key == key {
				return true
			}
		}
		return false
	}
	exe := `"` + distpkg.MSIFileRef("Notes.exe") + `"`
	clsid := toastActivatorCLSID("com.example.notes")
	for _, w := range [][3]string{
		{`Software\Classes\notes`, "", "URL:Notes"},
		{`Software\Classes\notes`, "URL Protocol", ""},
		{`Software\Classes\notes\shell\open\command`, "", exe + ` "%1"`},
		{`Software\Classes\com.example.notes.note`, "", "Notes Document"},
		{`Software\Classes\com.example.notes.note\shell\open\command`, "", exe + ` "%1"`},
		{`Software\Classes\.note\OpenWithProgids`, "com.example.notes.note", ""},
		{`Software\Classes\.note`, "", "com.example.notes.note"},
		{`Software\Classes\.md\OpenWithProgids`, "com.example.notes.md", ""},
		{`Software\Classes\Applications\Notes.exe\SupportedTypes`, ".md", ""},
		{`Software\Classes\CLSID\` + clsid + `\LocalServer32`, "", exe + " -ToastActivated"},
		{`Software\Classes\AppUserModelId\com.example.notes`, "CustomActivator", clsid},
	} {
		if !has(w[0], w[1], w[2]) {
			t.Errorf("no %v", w)
		}
	}
	if has(`Software\Classes\.md`, "", "com.example.notes.md") {
		t.Error("a type Asuka knows made the app's")
	}
	for _, k := range []string{`Software\Classes\notes`, `Software\Classes\com.example.notes.note`, `Software\Classes\CLSID\` + clsid, `Software\Classes\Applications\Notes.exe`} {
		if !removed(k) {
			t.Errorf("%s isn't removed with the app", k)
		}
	}
	if removed(`Software\Classes\.md\OpenWithProgids`) || removed(`Software\Classes\.md`) {
		t.Error("a key other apps share removed whole")
	}
	if k := msiRememberKey(app); k != `Software\Example Inc.\Notes` {
		t.Errorf("the folder's key %q", k)
	}
}

// The MSI of a build's folder: its files where they were, the file list
// left out, its asuka-app.json saying the MSI installed it.
func TestWriteWindowsMSI(t *testing.T) {
	app := msiTestApp(t, "")
	dist := t.TempDir()
	dir := filepath.Join(dist, "windows-amd64", "Notes")
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "Notes.exe"), []byte("MZ not much"), 0o644)
	os.WriteFile(filepath.Join(dir, ".asuka-files"), []byte("Notes.exe\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "assets", "a.txt"), []byte("a"), 0o644)
	if err := writeHostConfig(app, platformWindows, "windows-amd64", true, filepath.Join(dir, appconfig.File)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASUKA_WINDOWS_CERT", "")
	t.Setenv("ASUKA_WINDOWS_SIGN_COMMAND", "")
	f, err := writeWindowsMSI(app, &buildOptions{out: dist}, dir, "Notes.exe", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(f) != "notes-1.2.0-windows-amd64.msi" {
		t.Errorf("named %s", filepath.Base(f))
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	r, err := distpkg.ReadMSI(b)
	if err != nil {
		t.Fatal(err)
	}
	files, err := r.Files()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 || string(files["assets/a.txt"]) != "a" || files[".asuka-files"] != nil {
		t.Errorf("its files: %v", len(files))
	}
	var c appconfig.Config
	if err := json.Unmarshal(files[appconfig.File], &c); err != nil || c.Installer != "msi" || c.Name != "Notes" || c.Scheme != "notes" {
		t.Errorf("its settings: %+v %v", c, err)
	}
	prop := map[string]any{}
	for _, row := range r.Tables["Property"].Rows {
		prop[row[0].(string)] = row[1]
	}
	up, _ := msiUpgradeCode(app)
	if prop["ProductName"] != "Notes" || prop["Manufacturer"] != "Example Inc." || prop["ProductVersion"] != "1.2.0" || prop["UpgradeCode"] != up || prop["ARPURLINFOABOUT"] != "https://example.com" {
		t.Errorf("its properties: %v", prop)
	}
	// A version Windows Installer can't compare.
	app.cfg.Version = "300.0.0"
	if _, err := writeWindowsMSI(app, &buildOptions{out: dist}, dir, "Notes.exe", "amd64"); err == nil {
		t.Error("version 300")
	}
}
