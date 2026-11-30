package distpkg

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// An MSI is a Windows Installer package of an app's folder, as WiX
// writes one with MajorUpgrade, for IT departments' deployments (Intune,
// Configuration Manager, Group Policy) and msiexec: installed for every
// user of the PC, into Program Files, with an administrator's rights;
// silent with /qn (no dialogs of its own: Windows Installer's progress
// alone otherwise); listed in Installed apps with its icon, version and
// publisher; a newer version's package replaces the one installed (a
// major upgrade: the old product removed, then the new one installed, one
// entry left), an older one's refuses to install; msiexec /x removes it
// all. Its files are in a cabinet in it (MSZIP), each file a component of
// its own (its GUID the same in every version, for the file's path), the
// Start menu's shortcut and the registry's values the executable's.
type MSI struct {
	// ProductName is the app's name; Manufacturer, its publisher's.
	ProductName  string
	Manufacturer string
	// Version is the product's version, major.minor.build (at most 255,
	// 255 and 65535), which Windows Installer compares upgrades by;
	// Release, what tells two builds of a version apart (their product
	// codes differ: the newer replaces the older).
	Version string
	Release string
	// UpgradeCode is the app's GUID across its versions ({...}): every
	// version's package must have the same.
	UpgradeCode string
	// Arch is amd64 or arm64.
	Arch string
	// Folder is the folder's name in Program Files.
	Folder string
	// Files are the app's folder's files, their Paths relative to it,
	// slash-separated (Notes.exe, assets/logo.png); directories and links
	// aren't in an MSI.
	Files []File
	// Exe is the app's executable among the Files: the shortcut's, the
	// registry's values' (MSIFileRef).
	Exe string
	// Icon is an .ico: Installed apps' icon.
	Icon []byte
	// Description is a line about the app: the shortcut's, the package's.
	Description string
	// Homepage is the app's support link in Installed apps.
	Homepage string
	// AppUserModelID and ToastActivator ({CLSID}) are the Start menu
	// shortcut's, which toasts need of an app that isn't packaged.
	AppUserModelID string
	ToastActivator string
	// DesktopShortcut puts a shortcut on the public desktop too.
	DesktopShortcut bool
	// Registry are the values the package writes in HKEY_LOCAL_MACHINE
	// (its URL scheme's, its file types'), removed with it.
	Registry []MSIRegistry
	// RememberKey is a key of HKEY_LOCAL_MACHINE the package keeps its
	// folder in (InstallDir), where the next version's installs too.
	RememberKey string
	// Time is the files' time in the cabinet and the package's (Epoch's
	// by default).
	Time time.Time
}

// An MSIRegistry is a registry value under HKEY_LOCAL_MACHINE: its key
// (Software\Classes\notes), its name ("" is the key's default value) and
// its value, Formatted (MSIFileRef, MSIFormat). With Remove and no Name
// or Value, it's the key itself, deleted with all it has when the app is
// uninstalled.
type MSIRegistry struct {
	Key, Name, Value string
	Remove           bool
}

// MSIFormat is s as a Formatted string says it: its brackets escaped.
func MSIFormat(s string) string {
	return strings.NewReplacer("[", `[\[]`, "]", `[\]]`).Replace(s)
}

// MSIFileRef is what a Formatted string says for the installed path of
// the file at p (of MSI.Files).
func MSIFileRef(p string) string { return "[#" + msiFileKey(p) + "]" }

func msiHash(prefix, s string) string {
	h := sha1.Sum([]byte(strings.ToLower(s)))
	return fmt.Sprintf("%s%X", prefix, h[:16])
}

func msiFileKey(p string) string { return msiHash("fil", p) }
func msiCompKey(p string) string { return msiHash("cmp", p) }
func msiDirKey(p string) string  { return msiHash("dir", p) }

// msiGUID is a name-based (SHA-1) GUID of name in the namespace ns (a
// GUID), as Windows Installer writes them: upper case, in braces.
func msiGUID(ns, name string) string {
	h := sha1.Sum([]byte(strings.ToUpper(ns) + "\x00" + name))
	h[6] = h[6]&0x0f | 0x50
	h[8] = h[8]&0x3f | 0x80
	return fmt.Sprintf("{%X-%X-%X-%X-%X}", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

// MSIGUID is a GUID made of name, the same for the same name (an app's
// upgrade code, from its ID).
func MSIGUID(name string) string { return msiGUID("{6BA7B811-9DAD-11D1-80B4-00C04FD430C8}", name) }

// ValidGUID reports whether s is a GUID in braces, {XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX}.
func ValidGUID(s string) bool {
	if len(s) != 38 || s[0] != '{' || s[37] != '}' {
		return false
	}
	for i, c := range s[1:37] {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}

// MSIVersion is a version (1.2.3, 1.2.3-beta.1) as a ProductVersion:
// its major, minor and patch numbers, an error if they're past Windows
// Installer's (255, 255, 65535).
func MSIVersion(v string) (string, error) {
	core, _, _ := strings.Cut(v, "-")
	core, _, _ = strings.Cut(core, "+")
	parts := strings.Split(core, ".")
	var n [3]int
	for i := 0; i < 3; i++ {
		if i >= len(parts) {
			break
		}
		x, err := strconv.Atoi(parts[i])
		if err != nil || x < 0 {
			return "", fmt.Errorf("the version %q isn't numbers (1.2.3)", v)
		}
		n[i] = x
	}
	if n[0] > 255 || n[1] > 255 || n[2] > 65535 {
		return "", fmt.Errorf("the version %q is past what Windows Installer compares (255.255.65535)", v)
	}
	return fmt.Sprintf("%d.%d.%d", n[0], n[1], n[2]), nil
}

// MSIProductCode is the product code of m: a GUID of its upgrade code,
// version, release and architecture, a new one for each (a major
// upgrade's).
func MSIProductCode(m *MSI) string {
	v, err := MSIVersion(m.Version)
	if err != nil {
		v = m.Version
	}
	return msiGUID(strings.ToUpper(m.UpgradeCode), "product\x00"+v+"\x00"+m.Release+"\x00"+m.Arch)
}

// msiShortName is an 8.3 name for long, unique among used (upper case),
// as the Filename type wants beside a long one: long itself if it's one.
func msiShortName(long string, used map[string]bool) string {
	valid := func(s string) bool {
		base, ext, dot := strings.Cut(s, ".")
		if len(base) == 0 || len(base) > 8 || len(ext) > 3 || dot && len(ext) == 0 || strings.Contains(ext, ".") {
			return false
		}
		for _, c := range base + ext {
			if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'()-@^_`{}~", c)) {
				return false
			}
		}
		return true
	}
	if valid(long) && !used[strings.ToUpper(long)] {
		used[strings.ToUpper(long)] = true
		return long
	}
	clean := func(s string, n int) string {
		var b strings.Builder
		for _, c := range strings.ToUpper(s) {
			if c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' {
				b.WriteRune(c)
			}
			if b.Len() == n {
				break
			}
		}
		return b.String()
	}
	base, ext := long, ""
	if i := strings.LastIndexByte(long, '.'); i > 0 {
		base, ext = long[:i], long[i+1:]
	}
	b, e := clean(base, 6), clean(ext, 3)
	if b == "" {
		b = "FILE"
	}
	for n := 1; ; n++ {
		suffix := "~" + strconv.Itoa(n)
		s := b
		if len(s)+len(suffix) > 8 {
			s = s[:8-len(suffix)]
		}
		s += suffix
		if e != "" {
			s += "." + e
		}
		if !used[s] {
			used[s] = true
			return s
		}
	}
}

// peVersion is a Windows executable's or library's file version
// (VS_FIXEDFILEINFO's), "" for none.
func peVersion(f File) string {
	ext := strings.ToLower(path.Ext(f.Path))
	if ext != ".exe" && ext != ".dll" {
		return ""
	}
	r, err := f.Open()
	if err != nil {
		return ""
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil || len(b) < 2 || string(b[:2]) != "MZ" {
		return ""
	}
	sig := []byte{0xBD, 0x04, 0xEF, 0xFE}
	i := bytes.Index(b, sig)
	if i < 0 || i+16 > len(b) {
		return ""
	}
	le := binary.LittleEndian
	ms, ls := le.Uint32(b[i+8:]), le.Uint32(b[i+12:])
	return fmt.Sprintf("%d.%d.%d.%d", ms>>16, ms&0xFFFF, ls>>16, ls&0xFFFF)
}

// The standard actions' sequences, as WiX schedules them with
// MajorUpgrade (RemoveExistingProducts after InstallValidate: the old
// version goes first, whole).
var msiUISequence = []struct {
	action, condition string
	seq               int
}{
	{"FindRelatedProducts", "", 25},
	{"AppSearch", "", 50},
	{"AsukaRememberedFolder", "ASUKA_INSTALLDIR AND NOT INSTALLDIR", 51},
	{"LaunchConditions", "", 100},
	{"ValidateProductID", "", 700},
	{"CostInitialize", "", 800},
	{"FileCost", "", 900},
	{"CostFinalize", "", 1000},
	{"MigrateFeatureStates", "", 1200},
	{"ExecuteAction", "", 1300},
}

var msiExecuteSequence = []struct {
	action, condition string
	seq               int
}{
	{"FindRelatedProducts", "", 25},
	{"AppSearch", "", 50},
	{"AsukaRememberedFolder", "ASUKA_INSTALLDIR AND NOT INSTALLDIR", 51},
	{"LaunchConditions", "", 100},
	{"ValidateProductID", "", 700},
	{"CostInitialize", "", 800},
	{"FileCost", "", 900},
	{"CostFinalize", "", 1000},
	{"AsukaInstallLocation", "", 1001},
	{"MigrateFeatureStates", "", 1200},
	{"InstallValidate", "", 1400},
	{"RemoveExistingProducts", "", 1401},
	{"InstallInitialize", "", 1500},
	{"ProcessComponents", "", 1600},
	{"UnpublishFeatures", "", 1800},
	{"RemoveRegistryValues", "", 2600},
	{"RemoveShortcuts", "", 3200},
	{"RemoveFiles", "", 3500},
	{"RemoveFolders", "", 3600},
	{"CreateFolders", "", 3700},
	{"InstallFiles", "", 4000},
	{"CreateShortcuts", "", 4500},
	{"WriteRegistryValues", "", 5000},
	{"RegisterUser", "", 6000},
	{"RegisterProduct", "", 6100},
	{"PublishFeatures", "", 6300},
	{"PublishProduct", "", 6400},
	{"InstallFinalize", "", 6600},
}

const (
	msiComponent64    = 0x100
	msiUpgradeMigrate = 0x001
	msiUpgradeDetect  = 0x002
	msiUpgradeMaxIncl = 0x200
	msiRootHKLM       = 2
	msiLocatorRaw64   = 2 | 16
	msiCASetProperty  = 51
)

// WriteMSI writes the package at out.
func WriteMSI(m *MSI, out string) error {
	db, err := m.database()
	if err != nil {
		return err
	}
	upgrade := strings.ToUpper(m.UpgradeCode)
	streams, err := db.streams()
	if err != nil {
		return err
	}
	// The package code: the package's own, from what's in it.
	h := sha256.New()
	for _, s := range streams {
		h.Write([]byte(s.Name))
		h.Write(s.Data)
	}
	sum := h.Sum(nil)
	db.Summary.PackageCode = msiGUID(upgrade, fmt.Sprintf("package\x00%x", sum))
	last := &streams[len(streams)-1]
	s := db.Summary
	s.Codepage = msiCodepageOf(streams)
	last.Data = s.encode()
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	if err := writeCFB(f, msiInstallerCLSID, streams); err != nil {
		f.Close()
		os.Remove(out)
		return err
	}
	return f.Close()
}

// msiCodepageOf is the codepage the string pool of streams says.
func msiCodepageOf(streams []cfbStream) int {
	name := msiStreamName("_StringPool", true)
	for _, s := range streams {
		if s.Name == name && len(s.Data) >= 4 {
			return int(binary.LittleEndian.Uint32(s.Data) &^ 0x80000000)
		}
	}
	return 1252
}

// database is the package's tables.
func (m *MSI) database() (*msiDatabase, error) {
	// A copy, its upgrade code and version as the package has them.
	copied := *m
	m = &copied
	if !ValidGUID(m.UpgradeCode) {
		return nil, fmt.Errorf("distpkg: the upgrade code %q isn't a GUID ({XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX})", m.UpgradeCode)
	}
	m.UpgradeCode = strings.ToUpper(m.UpgradeCode)
	version, err := MSIVersion(m.Version)
	if err != nil {
		return nil, err
	}
	m.Version = version
	if m.ProductName == "" || m.Manufacturer == "" || m.Folder == "" {
		return nil, errors.New("distpkg: an MSI needs its product's name, its manufacturer and its folder")
	}
	platform := "x64"
	switch m.Arch {
	case "amd64":
	case "arm64":
		platform = "Arm64"
	default:
		return nil, fmt.Errorf("distpkg: an MSI for %q (amd64, arm64)", m.Arch)
	}
	t := m.Time
	if t.IsZero() {
		t = Epoch()
	}
	productCode := MSIProductCode(m)

	tables := map[string]*MSITable{}
	table := func(name string, cols ...MSIColumn) *MSITable {
		tb := &MSITable{Name: name, Columns: cols}
		tables[name] = tb
		return tb
	}
	k := func(name, typ string) MSIColumn { return MSIColumn{name, typ, true} }
	c := func(name, typ string) MSIColumn { return MSIColumn{name, typ, false} }
	property := table("Property", k("Property", "s72"), c("Value", "l0"))
	directory := table("Directory", k("Directory", "s72"), c("Directory_Parent", "S72"), c("DefaultDir", "l255"))
	component := table("Component", k("Component", "s72"), c("ComponentId", "S38"), c("Directory_", "s72"), c("Attributes", "i2"), c("Condition", "S255"), c("KeyPath", "S72"))
	feature := table("Feature", k("Feature", "s38"), c("Feature_Parent", "S38"), c("Title", "L64"), c("Description", "L255"), c("Display", "I2"), c("Level", "i2"), c("Directory_", "S72"), c("Attributes", "i2"))
	featureComponents := table("FeatureComponents", k("Feature_", "s38"), k("Component_", "s72"))
	file := table("File", k("File", "s72"), c("Component_", "s72"), c("FileName", "l255"), c("FileSize", "i4"), c("Version", "S72"), c("Language", "S20"), c("Attributes", "I2"), c("Sequence", "i4"))
	media := table("Media", k("DiskId", "i2"), c("LastSequence", "i4"), c("DiskPrompt", "L64"), c("Cabinet", "S255"), c("VolumeLabel", "S32"), c("Source", "S72"))
	shortcut := table("Shortcut", k("Shortcut", "s72"), c("Directory_", "s72"), c("Name", "l128"), c("Component_", "s72"), c("Target", "s72"), c("Arguments", "S255"),
		c("Description", "L255"), c("Hotkey", "I2"), c("Icon_", "S72"), c("IconIndex", "I2"), c("ShowCmd", "I2"), c("WkDir", "S72"),
		c("DisplayResourceDLL", "S255"), c("DisplayResourceId", "I2"), c("DescriptionResourceDLL", "S255"), c("DescriptionResourceId", "I2"))
	shortcutProperty := table("MsiShortcutProperty", k("MsiShortcutProperty", "s72"), c("Shortcut_", "s72"), c("PropertyKey", "s0"), c("PropVariantValue", "s0"))
	registry := table("Registry", k("Registry", "s72"), c("Root", "i2"), c("Key", "l255"), c("Name", "L255"), c("Value", "L0"), c("Component_", "s72"))
	icon := table("Icon", k("Name", "s72"), c("Data", "v0"))
	upgrade := table("Upgrade", k("UpgradeCode", "s38"), k("VersionMin", "S20"), k("VersionMax", "S20"), k("Language", "S255"), k("Attributes", "i4"), c("Remove", "S255"), c("ActionProperty", "s72"))
	launch := table("LaunchCondition", k("Condition", "s255"), c("Description", "l255"))
	custom := table("CustomAction", k("Action", "s72"), c("Type", "i2"), c("Source", "S72"), c("Target", "S255"))
	appSearch := table("AppSearch", k("Property", "s72"), k("Signature_", "s72"))
	regLocator := table("RegLocator", k("Signature_", "s72"), c("Root", "i2"), c("Key", "s255"), c("Name", "S255"), c("Type", "I2"))
	// AppSearch reads it for each search: none here but RegLocator's raw value.
	table("Signature", k("Signature", "s72"), c("FileName", "s255"), c("MinVersion", "S20"), c("MaxVersion", "S20"), c("MinSize", "I4"), c("MaxSize", "I4"), c("MinDate", "I4"), c("MaxDate", "I4"), c("Languages", "S255"))
	ui := table("InstallUISequence", k("Action", "s72"), c("Condition", "S255"), c("Sequence", "I2"))
	exec := table("InstallExecuteSequence", k("Action", "s72"), c("Condition", "S255"), c("Sequence", "I2"))

	row := func(tb *MSITable, v ...any) { tb.Rows = append(tb.Rows, v) }
	props := [][2]string{
		{"ProductName", m.ProductName},
		{"Manufacturer", m.Manufacturer},
		{"ProductVersion", m.Version},
		{"ProductCode", productCode},
		{"UpgradeCode", m.UpgradeCode},
		{"ProductLanguage", "1033"},
		{"ALLUSERS", "1"},
		{"ARPNOMODIFY", "1"},
		{"SecureCustomProperties", "ASUKA_UPGRADE;ASUKA_DOWNGRADE;ASUKA_INSTALLDIR"},
	}
	if len(m.Icon) > 0 {
		props = append(props, [2]string{"ARPPRODUCTICON", "app.ico"})
		row(icon, "app.ico", m.Icon)
	}
	if m.Homepage != "" {
		props = append(props, [2]string{"ARPURLINFOABOUT", m.Homepage}, [2]string{"ARPHELPLINK", m.Homepage})
	}
	if m.Description != "" {
		props = append(props, [2]string{"ARPCOMMENTS", m.Description})
	}
	for _, p := range props {
		row(property, p[0], p[1])
	}

	// The folders: Program Files\<Folder> and its folders.
	row(directory, "TARGETDIR", nil, "SourceDir")
	row(directory, "ProgramFiles64Folder", "TARGETDIR", ".")
	row(directory, "ProgramMenuFolder", "TARGETDIR", ".")
	if m.DesktopShortcut {
		row(directory, "DesktopFolder", "TARGETDIR", ".")
	}
	shortOf := map[string]map[string]bool{} // a directory's short names
	filename := func(dir, long string) string {
		if shortOf[dir] == nil {
			shortOf[dir] = map[string]bool{}
		}
		s := msiShortName(long, shortOf[dir])
		if s == long {
			return long
		}
		return s + "|" + long
	}
	row(directory, "INSTALLDIR", "ProgramFiles64Folder", filename("ProgramFiles64Folder", m.Folder))
	dirKey := map[string]string{".": "INSTALLDIR"}
	var ensureDir func(d string) string
	ensureDir = func(d string) string {
		if k, ok := dirKey[d]; ok {
			return k
		}
		parent := ensureDir(path.Dir(d))
		key := msiDirKey(d)
		dirKey[d] = key
		row(directory, key, parent, filename(parent, path.Base(d)))
		return key
	}

	row(feature, "Main", nil, m.ProductName, m.Description, 1, 1, "INSTALLDIR", 0)
	files := append([]File(nil), m.Files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	var cab []CabFile
	exeComp := ""
	attrs := msiComponent64
	for i, f := range files {
		if f.IsDir() || f.IsLink() {
			continue
		}
		p := strings.TrimPrefix(f.Path, "/")
		if p == "" || strings.Contains(p, "\\") {
			return nil, fmt.Errorf("distpkg: an MSI's file %q", f.Path)
		}
		size, err := f.Size()
		if err != nil {
			return nil, err
		}
		if size > 0x7FFFFFFF {
			return nil, fmt.Errorf("distpkg: %s is too big for an MSI", p)
		}
		dk := ensureDir(path.Dir(p))
		fk, ck := msiFileKey(p), msiCompKey(p)
		var ver, lang any
		if v := peVersion(f); v != "" {
			ver, lang = v, "0"
		}
		row(component, ck, msiGUID(m.UpgradeCode, "component\x00"+strings.ToLower(p)), dk, attrs, nil, fk)
		row(featureComponents, "Main", ck)
		row(file, fk, ck, filename(dk, path.Base(p)), int(size), ver, lang, nil, len(cab)+1)
		cab = append(cab, CabFile{Name: fk, File: files[i]})
		if p == strings.TrimPrefix(m.Exe, "/") {
			exeComp = ck
		}
	}
	if len(cab) == 0 {
		return nil, errors.New("distpkg: an MSI of no files")
	}
	if exeComp == "" {
		return nil, fmt.Errorf("distpkg: the executable %q isn't among the MSI's files", m.Exe)
	}
	row(media, 1, len(cab), nil, "#app.cab", nil, nil)

	// The Start menu's shortcut (and the desktop's): the executable's,
	// with the app's AppUserModelID and toasts' activator.
	exeKey := msiFileKey(strings.TrimPrefix(m.Exe, "/"))
	shortcuts := [][2]string{{"StartMenuShortcut", "ProgramMenuFolder"}}
	if m.DesktopShortcut {
		shortcuts = append(shortcuts, [2]string{"DesktopShortcut", "DesktopFolder"})
	}
	for _, s := range shortcuts {
		var desc any
		if m.Description != "" {
			desc = m.Description
		}
		row(shortcut, s[0], s[1], filename(s[1], m.ProductName), exeComp, "[#"+exeKey+"]", nil, desc, nil, nil, nil, nil, "INSTALLDIR", nil, nil, nil, nil)
		if m.AppUserModelID != "" {
			row(shortcutProperty, s[0]+"AppID", s[0], "{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}, 5", MSIFormat(m.AppUserModelID))
		}
		if m.ToastActivator != "" {
			row(shortcutProperty, s[0]+"Toasts", s[0], "{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}, 26", m.ToastActivator)
		}
	}

	// The registry's values, the executable's component's.
	for i, r := range m.Registry {
		name, value := any(nil), any(nil)
		if r.Remove {
			name = "-"
		} else {
			if r.Name != "" {
				name = MSIFormat(r.Name)
			}
			if r.Value != "" {
				value = r.Value
				if strings.HasPrefix(r.Value, "#") {
					value = "#" + r.Value
				}
			}
		}
		row(registry, fmt.Sprintf("reg%04d", i+1), msiRootHKLM, MSIFormat(r.Key), name, value, exeComp)
	}
	// The folder it's installed in, for the next version to install in:
	// read back (AppSearch) before costing, where INSTALLDIR wasn't given.
	if m.RememberKey != "" {
		row(registry, "regInstallDir", msiRootHKLM, MSIFormat(m.RememberKey), "InstallDir", "[INSTALLDIR]", exeComp)
		row(appSearch, "ASUKA_INSTALLDIR", "AsukaInstallDir")
		row(regLocator, "AsukaInstallDir", msiRootHKLM, MSIFormat(m.RememberKey), "InstallDir", msiLocatorRaw64)
	}
	row(custom, "AsukaRememberedFolder", msiCASetProperty, "INSTALLDIR", "[ASUKA_INSTALLDIR]")
	row(custom, "AsukaInstallLocation", msiCASetProperty, "ARPINSTALLLOCATION", "[INSTALLDIR]")

	// A major upgrade of every version up to this one (this one too: a
	// rebuild, its release another); a newer one installed refuses this.
	row(upgrade, m.UpgradeCode, nil, m.Version, nil, msiUpgradeMigrate|msiUpgradeMaxIncl, nil, "ASUKA_UPGRADE")
	row(upgrade, m.UpgradeCode, m.Version, nil, nil, msiUpgradeDetect, nil, "ASUKA_DOWNGRADE")
	row(launch, "NOT ASUKA_DOWNGRADE OR Installed", "A newer version of [ProductName] is already installed.")
	for _, s := range msiUISequence {
		if s.action == "AsukaRememberedFolder" && m.RememberKey == "" {
			continue
		}
		row(ui, s.action, nilIfEmpty(s.condition), s.seq)
	}
	for _, s := range msiExecuteSequence {
		if s.action == "AsukaRememberedFolder" && m.RememberKey == "" {
			continue
		}
		row(exec, s.action, nilIfEmpty(s.condition), s.seq)
	}

	var cabBuf bytes.Buffer
	if _, err := writeCab(&cabBuf, cab, t); err != nil {
		return nil, err
	}
	db := &msiDatabase{Streams: map[string][]byte{"app.cab": cabBuf.Bytes()}}
	names := make([]string, 0, len(tables))
	for n := range tables {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		// Empty ones too: an action reads a table it needs, rows or none
		// (AppSearch, Signature).
		db.Tables = append(db.Tables, tables[n])
	}
	db.Summary = msiSummary{
		Title:     "Installation Database",
		Subject:   m.ProductName,
		Author:    m.Manufacturer,
		Keywords:  "Installer",
		Comments:  "This installer database contains the logic and data required to install " + m.ProductName + ".",
		Template:  platform + ";1033",
		Created:   t,
		Schema:    500,
		WordCount: 2, // compressed, long names, elevated (per-machine)
		AppName:   "Asuka",
		Security:  2,
	}
	return db, nil
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ICO is an .ico of PNG images of square sizes: what Windows Installer
// keeps an app's icon as (Installed apps').
func ICO(pngs [][]byte, sizes []int) []byte {
	le := binary.LittleEndian
	var b bytes.Buffer
	binary.Write(&b, le, uint16(0))
	binary.Write(&b, le, uint16(1))
	binary.Write(&b, le, uint16(len(pngs)))
	off := 6 + 16*len(pngs)
	for i, p := range pngs {
		s := sizes[i]
		if s >= 256 {
			s = 0
		}
		b.WriteByte(byte(s))
		b.WriteByte(byte(s))
		b.WriteByte(0)
		b.WriteByte(0)
		binary.Write(&b, le, uint16(1))
		binary.Write(&b, le, uint16(32))
		binary.Write(&b, le, uint32(len(p)))
		binary.Write(&b, le, uint32(off))
		off += len(p)
	}
	for _, p := range pngs {
		b.Write(p)
	}
	return b.Bytes()
}
