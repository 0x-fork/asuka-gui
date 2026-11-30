package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/egoist/asuka/internal/appconfig"
	"github.com/egoist/asuka/internal/distpkg"
	"github.com/egoist/asuka/internal/filetype"
	iupdate "github.com/egoist/asuka/internal/update"
)

// A Windows app's MSI (<name>-<version>-windows-<arch>.msi): a Windows
// Installer package of the app's folder, per machine, for IT
// departments: msiexec /i notes.msi /qn installs it for every user into
// Program Files (an administrator's), with a Start menu shortcut, an
// entry in Installed apps (its icon, version, publisher and homepage),
// and its URL scheme, file types and toasts' activator registered for
// the machine; msiexec /x removes it all. A newer version's package
// replaces the installed one (a major upgrade, as WiX's MajorUpgrade:
// one entry left), an older one's won't install over it. Written in Go
// (internal/distpkg), from any system, signed as the .exe is. The app
// doesn't update itself where the MSI put it (its asuka-app.json says
// "installer": "msi": update.unsupported() is .managed): the next MSI,
// deployed as the first was, updates it.

// msiUpgradeCode is the app's upgrade code: asuka.toml's
// windows.upgradeCode, else a GUID of its ID.
func msiUpgradeCode(app *asukaApp) (string, error) {
	if c := strings.TrimSpace(app.cfg.Windows.UpgradeCode); c != "" {
		if !strings.HasPrefix(c, "{") {
			c = "{" + c + "}"
		}
		if !distpkg.ValidGUID(c) {
			return "", fmt.Errorf("asuka.toml's windows.upgradeCode %q isn't a GUID (XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX)", app.cfg.Windows.UpgradeCode)
		}
		return strings.ToUpper(c), nil
	}
	return distpkg.MSIGUID("asuka.msi.upgrade:" + windowsAUMID(app)), nil
}

// msiRegistry is what the MSI registers for the machine, under
// HKEY_LOCAL_MACHINE\Software\Classes: what the app registers for the
// user as it starts when it's in a folder of the user's (instance.c,
// notify.c), its URL scheme, its file types (a ProgID each, the
// extensions' OpenWithProgids), and its toasts' activator.
func msiRegistry(app *asukaApp, exe string) []distpkg.MSIRegistry {
	name := distpkg.MSIFormat(app.displayName())
	run := `"` + distpkg.MSIFileRef(exe) + `"`
	var r []distpkg.MSIRegistry
	key := func(k string) { r = append(r, distpkg.MSIRegistry{Key: k, Remove: true}) }
	val := func(k, n, v string) { r = append(r, distpkg.MSIRegistry{Key: k, Name: n, Value: v}) }
	if s := strings.ToLower(app.cfg.Scheme); s != "" {
		k := `Software\Classes\` + s
		key(k)
		val(k, "", "URL:"+name)
		val(k, "URL Protocol", "")
		val(k+`\DefaultIcon`, "", run+",0")
		val(k+`\shell\open\command`, "", run+` "%1"`)
	}
	types := app.cfg.fileTypes()
	ids := map[int]int{}
	for i, t := range types {
		if t.icon != "" {
			ids[i] = fileTypeIconID(i)
		}
	}
	if len(types) > 0 {
		key(`Software\Classes\Applications\` + exe)
	}
	for _, t := range windowsFileTypes(types, ids) {
		prog := filetype.ProgID(app.cfg.ID, t)
		k := `Software\Classes\` + prog
		key(k)
		val(k, "", distpkg.MSIFormat(t.Name))
		icon := run + ",0"
		if t.Icon != 0 {
			icon = run + ",-" + strconv.Itoa(t.Icon)
		}
		val(k+`\DefaultIcon`, "", icon)
		val(k+`\shell\open\command`, "", run+` "%1"`)
		for _, e := range t.Extensions {
			ext := "." + strings.ToLower(strings.TrimPrefix(e, "."))
			val(`Software\Classes\`+ext+`\OpenWithProgids`, prog, "")
			if t.Own {
				val(`Software\Classes\`+ext, "", prog)
			}
			val(`Software\Classes\Applications\`+exe+`\SupportedTypes`, ext, "")
		}
	}
	// The toasts' activator (platform/notify): COM starts the app for a
	// toast's click; the AppUserModelID names it and the activator.
	aumid := windowsAUMID(app)
	clsid := toastActivatorCLSID(aumid)
	k := `Software\Classes\CLSID\` + clsid
	key(k)
	val(k, "", name)
	val(k+`\LocalServer32`, "", run+" -ToastActivated")
	k = `Software\Classes\AppUserModelId\` + aumid
	key(k)
	val(k, "DisplayName", name)
	val(k, "CustomActivator", clsid)
	return r
}

// msiRememberKey is the key of HKEY_LOCAL_MACHINE the MSI keeps the
// folder it installed in under (Software\<publisher>\<name>), where the
// next version installs too.
func msiRememberKey(app *asukaApp) string {
	clean := func(s string) string {
		s = strings.Map(func(r rune) rune {
			if r == '\\' || r == '/' || r < ' ' {
				return '-'
			}
			return r
		}, strings.TrimSpace(s))
		if s == "" {
			s = "App"
		}
		return s
	}
	return `Software\` + clean(windowsPublisher(app)) + `\` + clean(app.displayName())
}

// writeWindowsMSI writes the MSI of the app's folder (dir, exe in it)
// for goarch beside it, signed if a certificate is set, and returns it.
func writeWindowsMSI(app *asukaApp, o *buildOptions, dir, exe, goarch string) (string, error) {
	upgrade, err := msiUpgradeCode(app)
	if err != nil {
		return "", err
	}
	if _, err := distpkg.MSIVersion(app.cfg.Version); err != nil {
		return "", err
	}
	files, err := distpkg.FromDir(dir, "", func(rel string) bool { return rel == iupdate.FileList })
	if err != nil {
		return "", err
	}
	var out []distpkg.File
	for _, f := range files {
		if f.IsDir() || f.IsLink() {
			continue
		}
		f.Path = strings.TrimPrefix(f.Path, "/")
		if f.Path == appconfig.File {
			// The app's settings, saying the MSI installed it.
			b, err := os.ReadFile(f.Src)
			if err != nil {
				return "", err
			}
			var c appconfig.Config
			if err := json.Unmarshal(b, &c); err != nil {
				return "", fmt.Errorf("%s: %w", appconfig.File, err)
			}
			c.Installer = "msi"
			if b, err = json.MarshalIndent(&c, "", "  "); err != nil {
				return "", err
			}
			f.Src, f.Data = "", append(b, '\n')
		}
		out = append(out, f)
	}
	var ico []byte
	if app.cfg.Icon != "" {
		images, sizes, err := iconImages(app.cfg.Icon)
		if err != nil {
			return "", fmt.Errorf("icon: %w", err)
		}
		ico = distpkg.ICO(images, sizes)
	}
	m := &distpkg.MSI{
		ProductName:     app.displayName(),
		Manufacturer:    windowsPublisher(app),
		Version:         app.cfg.Version,
		Release:         strconv.Itoa(app.cfg.Build),
		UpgradeCode:     upgrade,
		Arch:            goarch,
		Folder:          sanitizeExe(app.displayName()),
		Files:           out,
		Exe:             exe,
		Icon:            ico,
		Description:     strings.TrimSpace(app.cfg.Linux.Summary),
		Homepage:        app.cfg.Windows.Homepage,
		AppUserModelID:  windowsAUMID(app),
		ToastActivator:  toastActivatorCLSID(windowsAUMID(app)),
		DesktopShortcut: app.cfg.Windows.DesktopShortcut,
		Registry:        msiRegistry(app, exe),
		RememberKey:     msiRememberKey(app),
	}
	file := releaseFile(app, o, "windows", goarch, ".msi")
	os.Remove(file)
	if err := distpkg.WriteMSI(m, file); err != nil {
		os.Remove(file)
		return "", err
	}
	if _, err := signWindows(file, app.displayName(), o.verbose); err != nil {
		os.Remove(file)
		return "", err
	}
	return file, nil
}
