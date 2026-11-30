package windows_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// msiInstalled is what Windows says of the app an MSI installed: its
// folder's entries in Program Files, its entries in Installed apps (the
// Uninstall keys named for it), the icon Windows Installer keeps for it,
// the Start menu's shortcut (the machine's) and its AppUserModelID, and
// what it registered for the machine.
type msiInstalled struct {
	Files     []string
	Entries   []msiEntry
	Icon      string
	Shortcut  string
	AppID     string
	Scheme    string
	Protocol  string
	ProgID    string
	OpenWith  bool
	Activator string
	UserKeys  []string
}

type msiEntry struct {
	Key, Name, Version, Publisher, Location, Uninstall, URL string
	Installer                                               int
}

func (w *windows) msiInstalled(t *testing.T, name, scheme, progID, clsid string) msiInstalled {
	t.Helper()
	out := w.ps(t, `$dir = Join-Path $env:ProgramFiles '`+name+`'
$r = [ordered]@{Files = @(); Entries = @(); Icon = ''; Shortcut = ''; AppID = ''; Scheme = ''; Protocol = $null; ProgID = ''; OpenWith = $false; Activator = ''; UserKeys = @()}
if (Test-Path $dir) { $r.Files = @(Get-ChildItem -Force -Recurse -Name $dir | Sort-Object | ForEach-Object { [string]$_ }) }
$r.Entries = @(Get-ChildItem 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall' | ForEach-Object { Get-ItemProperty $_.PSPath } | Where-Object { $_.DisplayName -eq '`+name+`' } | ForEach-Object {
  [ordered]@{Key = $_.PSChildName; Name = $_.DisplayName; Version = $_.DisplayVersion; Publisher = $_.Publisher; Location = $_.InstallLocation; Uninstall = $_.UninstallString; URL = $_.URLInfoAbout; Installer = [int]$_.WindowsInstaller}
})
$p = Get-ChildItem 'HKLM:\SOFTWARE\Classes\Installer\Products' | ForEach-Object { Get-ItemProperty $_.PSPath } | Where-Object { $_.ProductName -eq '`+name+`' } | Select-Object -First 1
if ($p -and $p.ProductIcon -and (Test-Path $p.ProductIcon)) { $r.Icon = $p.ProductIcon }
$lnk = Join-Path $env:ProgramData 'Microsoft\Windows\Start Menu\Programs\`+name+`.lnk'
if (Test-Path $lnk) { $r.Shortcut = (New-Object -ComObject WScript.Shell).CreateShortcut($lnk).TargetPath }
$a = Get-StartApps | Where-Object { $_.Name -eq '`+name+`' } | Select-Object -First 1
if ($a) { $r.AppID = $a.AppID }
$k = 'HKLM:\SOFTWARE\Classes\`+scheme+`'
if (Test-Path "$k\shell\open\command") { $r.Scheme = (Get-ItemProperty "$k\shell\open\command").'(default)' }
if (Test-Path $k) { $v = (Get-Item $k).GetValue('URL Protocol', $null); if ($v -ne $null) { $r.Protocol = "$((Get-Item $k).GetValueKind('URL Protocol')):$v" } }
if (Test-Path 'HKLM:\SOFTWARE\Classes\`+progID+`\shell\open\command') { $r.ProgID = (Get-ItemProperty 'HKLM:\SOFTWARE\Classes\`+progID+`\shell\open\command').'(default)' }
if (Test-Path 'HKLM:\SOFTWARE\Classes\.asukamsi\OpenWithProgids') { $r.OpenWith = (Get-Item 'HKLM:\SOFTWARE\Classes\.asukamsi\OpenWithProgids').GetValueNames() -contains '`+progID+`' }
if (Test-Path 'HKLM:\SOFTWARE\Classes\CLSID\`+clsid+`\LocalServer32') { $r.Activator = (Get-ItemProperty 'HKLM:\SOFTWARE\Classes\CLSID\`+clsid+`\LocalServer32').'(default)' }
$r.UserKeys = @('HKCU:\Software\Classes\`+scheme+`', 'HKCU:\Software\Classes\`+progID+`', 'HKCU:\Software\Classes\CLSID\`+clsid+`', 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\dev.asuka.msitest') | Where-Object { Test-Path $_ }
$r | ConvertTo-Json -Compress -Depth 4`)
	var r msiInstalled
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &r); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return r
}

// msiexec runs msiexec with args as an administrator (the VM's agent),
// silently, logging to log, and returns its exit code.
func (w *windows) msiexec(t *testing.T, log string, args ...string) string {
	t.Helper()
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = psQuote(a)
	}
	return w.ps(t, `$p = Start-Process msiexec.exe -ArgumentList (@(`+strings.Join(quoted, ", ")+`, '/qn', '/l*v', `+psQuote(log)+`) | ForEach-Object { if ($_ -match ' ') { '"' + $_ + '"' } else { $_ } }) -Wait -PassThru
"exit $($p.ExitCode)"`)
}

// The MSI asuka build makes (--package msi), as IT deploys it:
// msiexec /i /qn installs the app 1.0.0 for every user, into Program
// Files, with the Start menu's shortcut (the machine's, its
// AppUserModelID the app's), an entry in Installed apps (its version,
// publisher, homepage and icon) and its URL scheme and file type
// registered for the machine; the app runs from there and says it
// doesn't update itself (the MSI does), registering nothing for the user;
// 1.1.0's MSI replaces it, leaving one entry; 1.0.0's won't go over
// 1.1.0; msiexec /x /qn takes it all away.
func TestMSI(t *testing.T) {
	w := onWindows(t)
	zig(t)
	local, guest := w.job(t)
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	const name, id, scheme = "Updater", "dev.asuka.msitest", "asukamsitest"
	progID := id + ".asukamsi"
	if r := w.msiInstalled(t, name, scheme, progID, "{}"); len(r.Entries) > 0 || len(r.Files) > 0 {
		t.Skipf("%s is installed in the VM already (%+v): uninstall it first", name, r.Entries)
	}
	// The updater's app, with a URL scheme, a file type of its own and a
	// publisher; its updates set up (the feed's never read).
	app := filepath.Join(local, "app")
	copyTree(t, filepath.Join(root, "e2e", "testdata", "updater"), app)
	copyTo(t, filepath.Join(root, "examples", "counter", "icon.png"), filepath.Join(app, "icon.png"))
	toml, err := os.ReadFile(filepath.Join(app, "asuka.toml"))
	if err != nil {
		t.Fatal(err)
	}
	toml = []byte(strings.Replace(string(toml), `id = "dev.asuka.updatertest"`, `id = "`+id+`"`+"\n"+`scheme = "`+scheme+`"`+"\n"+`icon = "icon.png"`, 1) +
		"\n[[fileTypes]]\nname = \"Asuka MSI Test\"\nextensions = [\"asukamsi\"]\n\n[windows]\npublisher = \"Asuka MSI Test Inc.\"\nhomepage = \"https://example.com/msitest\"\n")
	if err := os.WriteFile(filepath.Join(app, "asuka.toml"), toml, 0o644); err != nil {
		t.Fatal(err)
	}
	pub, _, _ := ed25519.GenerateKey(nil)
	// 1.1.0's MSI signed, as the .exe is (ASUKA_WINDOWS_CERT): with a
	// certificate made in Windows, by osslsigncode off it.
	cert := ""
	if _, err := exec.LookPath("osslsigncode"); err == nil || w.vm == "" {
		pfx := guest + `\test.pfx`
		thumb := w.ps(t, `$c = New-SelfSignedCertificate -Type CodeSigningCert -Subject 'CN=Asuka MSI Test Inc.' -CertStoreLocation 'Cert:\CurrentUser\My'
Export-PfxCertificate -Cert $c -FilePath '`+pfx+`' -Password (ConvertTo-SecureString -String 'asuka' -Force -AsPlainText) | Out-Null
$c.Thumbprint`)
		thumb = thumb[strings.LastIndex(thumb, "\n")+1:]
		defer w.ps(t, `Remove-Item 'Cert:\CurrentUser\My\`+thumb+`' -ErrorAction SilentlyContinue; "ok"`)
		cert = w.local(pfx)
	} else {
		t.Log("osslsigncode isn't here: the MSI isn't signed")
	}
	msi := map[string]string{}
	for _, v := range []string{"1.0.0", "1.1.0"} {
		out := filepath.Join(local, v)
		c := exec.Command("go", "run", "./cmd/asuka", "build", "--platform", "windows", "--arch", w.arch, "--version", v, "--package", "msi", "-o", out, app)
		c.Dir = root
		signWith := ""
		if v == "1.1.0" {
			signWith = cert
		}
		c.Env = append(os.Environ(), "ASUKA_WINDOWS_CERT="+signWith, "ASUKA_WINDOWS_CERT_PASSWORD=asuka", "ASUKA_WINDOWS_TIMESTAMP=none",
			"ASUKA_WINDOWS_SIGN_COMMAND=", "ASUKA_UPDATE_PRIVATE_KEY=",
			"ASUKA_UPDATE_PUBLIC_KEY="+base64.StdEncoding.EncodeToString(pub), "ASUKA_UPDATE_URL=http://127.0.0.1:9/updates")
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatalf("asuka build %s: %v\n%s", v, err, b)
		}
		f := filepath.Join(out, "windows-"+w.arch, "updater-"+v+"-windows-"+w.arch+".msi")
		if _, err := os.Stat(f); err != nil {
			t.Fatal(err)
		}
		// Where Windows Installer's service reads it: not the agent's
		// shared drive.
		msi[v] = `C:\ProgramData\asuka-msi-test\updater-` + v + `.msi`
		w.ps(t, `New-Item -ItemType Directory -Force 'C:\ProgramData\asuka-msi-test' | Out-Null; Copy-Item `+psQuote(guest+`\`+v+`\windows-`+w.arch+`\updater-`+v+`-windows-`+w.arch+`.msi`)+` `+psQuote(msi[v])+` -Force; 'ok'`)
	}
	// A log a step, what went wrong in each said if the test fails.
	var steps []string
	logs := func(step string) string {
		steps = append(steps, step)
		return `C:\ProgramData\asuka-msi-test\` + step + `.log`
	}
	defer func() {
		if t.Failed() {
			for _, s := range steps {
				log := `C:\ProgramData\asuka-msi-test\` + s + `.log`
				b := w.ps(t, `if (Test-Path '`+log+`') { Select-String -Path '`+log+`' -Pattern 'Return value 3|error code|Error \d{4}' -Context 3,1 | Select-Object -First 20 | Out-String -Width 400 }`)
				t.Logf("msiexec's log of %s:\n%s", s, b)
			}
		}
		// Whatever the test left.
		for _, v := range []string{"1.1.0", "1.0.0"} {
			w.msiexec(t, `C:\ProgramData\asuka-msi-test\cleanup.log`, "/x", msi[v])
		}
		w.ps(t, `Remove-Item -Recurse -Force 'C:\ProgramData\asuka-msi-test' -ErrorAction SilentlyContinue; 'ok'`)
	}()

	if out := w.msiexec(t, logs("install-1.0.0"), "/i", msi["1.0.0"]); !strings.HasSuffix(out, "exit 0") {
		t.Fatalf("msiexec /i 1.0.0: %s", out)
	}
	// The Start menu lists the shortcut once the shell has seen it.
	var r msiInstalled
	for i := 0; i < 20; i++ {
		if r = w.msiInstalled(t, name, scheme, progID, "{}"); r.AppID != "" {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	dir := `C:\Program Files\` + name
	slices.Sort(r.Files)
	if strings.Join(r.Files, ",") != `Updater.exe,asuka-app.json` {
		t.Errorf("Program Files\\Updater has %v", r.Files)
	}
	if len(r.Entries) != 1 {
		t.Fatalf("Installed apps' entries: %+v", r.Entries)
	}
	e := r.Entries[0]
	if e.Version != "1.0.0" || e.Publisher != "Asuka MSI Test Inc." || !strings.EqualFold(strings.TrimSuffix(e.Location, `\`), dir) ||
		e.Installer != 1 || !strings.Contains(strings.ToLower(e.Uninstall), "msiexec.exe /x"+strings.ToLower(e.Key)) || e.URL != "https://example.com/msitest" {
		t.Errorf("Installed apps says %+v", e)
	}
	if !strings.HasSuffix(strings.ToLower(r.Icon), `\app.ico`) {
		t.Errorf("Installed apps' icon %q", r.Icon)
	}
	if r.Shortcut != dir+`\Updater.exe` || r.AppID != id {
		t.Errorf("the Start menu's shortcut: %q, its app ID %q", r.Shortcut, r.AppID)
	}
	exe := `"` + dir + `\Updater.exe"`
	if r.Scheme != exe+` "%1"` || r.Protocol != "String:" || r.ProgID != exe+` "%1"` || !r.OpenWith {
		t.Errorf("registered for the machine: scheme %q (URL Protocol %q), ProgID %q, OpenWithProgids %v", r.Scheme, r.Protocol, r.ProgID, r.OpenWith)
	}
	if !strings.Contains(w.ps(t, `Get-Content '`+dir+`\asuka-app.json'`), `"installer": "msi"`) {
		t.Error(`the app's settings don't say "installer": "msi"`)
	}

	// The app, from Program Files: it doesn't update itself.
	os.MkdirAll(filepath.Join(local, "data"), 0o755)
	os.WriteFile(filepath.Join(local, "data", "selfupdate"), nil, 0o644)
	out, err := w.run(t, guest, dir+`\Updater.exe`, map[string]string{"ASUKA_DATA": guest + `\data`})
	report, _ := os.ReadFile(filepath.Join(local, "data", "report"))
	if err != nil || !strings.Contains(string(report), "check failed: update: a package manager or an app store installed the app") {
		t.Errorf("the installed app: %v\n%s\n%s", err, report, out)
	}
	if r := w.msiInstalled(t, name, scheme, progID, "{}"); len(r.UserKeys) > 0 {
		t.Errorf("the app registered for the user: %v", r.UserKeys)
	}

	// 1.1.0's MSI over it: one entry, the new version's.
	if out := w.msiexec(t, logs("upgrade-1.1.0"), "/i", msi["1.1.0"]); !strings.HasSuffix(out, "exit 0") {
		t.Fatalf("msiexec /i 1.1.0: %s", out)
	}
	r = w.msiInstalled(t, name, scheme, progID, "{}")
	if len(r.Entries) != 1 || r.Entries[0].Version != "1.1.0" || r.Entries[0].Key == e.Key {
		t.Errorf("after 1.1.0's MSI: %+v", r.Entries)
	}
	if cert != "" {
		if s := w.ps(t, `(Get-AuthenticodeSignature '`+msi["1.1.0"]+`').SignerCertificate.Subject`); s != "CN=Asuka MSI Test Inc." {
			t.Errorf("1.1.0's MSI is signed by %q", s)
		}
	}
	if v := w.ps(t, `(Get-Content '`+dir+`\asuka-app.json' | ConvertFrom-Json).version`); v != "1.1.0" {
		t.Errorf("the app's settings say %q", v)
	}
	// 1.0.0's won't go over 1.1.0 (1603: its launch condition).
	if out := w.msiexec(t, logs("downgrade-1.0.0"), "/i", msi["1.0.0"]); !strings.HasSuffix(out, "exit 1603") {
		t.Errorf("1.0.0 over 1.1.0: %s", out)
	}
	if r := w.msiInstalled(t, name, scheme, progID, "{}"); len(r.Entries) != 1 || r.Entries[0].Version != "1.1.0" {
		t.Errorf("after 1.0.0's MSI: %+v", r.Entries)
	}

	// msiexec /x, as Installed apps' uninstall, silently: all of it gone.
	key := r.Entries[0].Key
	if out := w.msiexec(t, logs("uninstall"), "/x", key); !strings.HasSuffix(out, "exit 0") {
		t.Fatalf("msiexec /x: %s", out)
	}
	var after msiInstalled
	for i := 0; i < 20; i++ {
		if after = w.msiInstalled(t, name, scheme, progID, "{}"); after.AppID == "" {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if len(after.Files) > 0 || len(after.Entries) > 0 || after.Shortcut != "" || after.AppID != "" || after.Scheme != "" || after.Protocol != "" ||
		after.ProgID != "" || after.OpenWith || after.Icon != "" {
		t.Errorf("after uninstalling: %+v", after)
	}
	if left := w.ps(t, `@(if (Test-Path 'C:\Program Files\Updater') { 'folder' }; if (Test-Path 'HKLM:\SOFTWARE\Asuka MSI Test Inc.\Updater') { 'remembered folder' }; if (Test-Path 'HKLM:\SOFTWARE\Classes\AppUserModelId\`+id+`') { 'AppUserModelId' }) -join ','`); left != "" {
		t.Errorf("left after uninstalling: %s", left)
	}
}
