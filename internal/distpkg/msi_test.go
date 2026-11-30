package distpkg

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A compound file read back: small streams from the mini stream, big
// ones from the FAT's chains, and one big enough for DIFAT sectors (more
// than the header's 109 FAT sectors: past 7 MB).
func TestCFB(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	big := make([]byte, 9<<20)
	rng.Read(big)
	streams := []cfbStream{
		{Name: "\x05SummaryInformation", Data: []byte("summary")},
		{Name: "a", Data: bytes.Repeat([]byte{1}, 4095)},
		{Name: "b", Data: bytes.Repeat([]byte{2}, 4096)},
		{Name: "empty"},
		{Name: "big", Data: big},
	}
	for i := 0; i < 40; i++ {
		streams = append(streams, cfbStream{Name: fmt.Sprintf("s%02d", i), Data: bytes.Repeat([]byte{byte(i)}, i*97)})
	}
	var b bytes.Buffer
	clsid := [16]byte{1, 2, 3}
	if err := writeCFB(&b, clsid, streams); err != nil {
		t.Fatal(err)
	}
	if b.Len()%512 != 0 {
		t.Errorf("%d bytes, not whole sectors", b.Len())
	}
	if n := binary.LittleEndian.Uint32(b.Bytes()[72:]); n == 0 {
		t.Error("no DIFAT sectors for 9 MB")
	}
	got, gotCLSID, err := readCFB(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if gotCLSID != clsid || len(got) != len(streams) {
		t.Fatalf("%d streams, class %x", len(got), gotCLSID)
	}
	for _, s := range streams {
		if !bytes.Equal(got[s.Name], s.Data) {
			t.Errorf("%q: %d bytes back, want %d", s.Name, len(got[s.Name]), len(s.Data))
		}
	}
	if err := writeCFB(&b, clsid, []cfbStream{{Name: "x"}, {Name: "X"}}); err == nil {
		t.Error("two streams of one name in upper case")
	}
	if err := writeCFB(&b, clsid, []cfbStream{{Name: strings.Repeat("n", 32)}}); err == nil {
		t.Error("a name of 32")
	}
}

// The directory's tree orders names as compound files do: by length,
// then in upper case.
func TestCFBOrder(t *testing.T) {
	for _, c := range []struct {
		a, b string
		less bool
	}{{"b", "aa", true}, {"aa", "b", false}, {"abc", "ABD", true}, {"ABC", "abc", false}} {
		if got := cfbLess(cfbName16(c.a), cfbName16(c.b)); got != c.less {
			t.Errorf("%q < %q = %v", c.a, c.b, got)
		}
	}
}

// Stream names compressed as msi.dll's (Wine's encode_streamname): two
// characters a code unit, a table's after U+4840.
func TestMSIStreamName(t *testing.T) {
	for _, c := range []struct {
		name  string
		table bool
		want  []rune
	}{
		{"_Tables", true, []rune{0x4840, 0x3f7f, 0x4164, 0x422f, 0x4836}},
		{"app.cab", false, []rune{0x44e4, 0x47b3, 0x4126, 0x4825}},
		{"a", false, []rune{0x4824}},
	} {
		got := []rune(msiStreamName(c.name, c.table))
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: %U, want %U", c.name, got, c.want)
		}
		if back, table := msiDecodeStreamName(string(got)); back != c.name || table != c.table {
			t.Errorf("%q back: %q %v", c.name, back, table)
		}
	}
}

// A cabinet read back, MSZIP's blocks decompressed and their checksums
// checked; files spanning blocks.
func TestCab(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	noise := make([]byte, 100_000)
	rng.Read(noise)
	files := []CabFile{
		{Name: "one", File: File{Data: []byte("hello")}},
		{Name: "noise", File: File{Data: noise}},
		{Name: "zeros", File: File{Data: make([]byte, 200_000)}},
		{Name: "none", File: File{}},
		{Name: "naïve", File: File{Data: []byte("utf-8")}},
	}
	var b bytes.Buffer
	n, err := writeCab(&b, files, time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(b.Len()) {
		t.Errorf("size %d, wrote %d", n, b.Len())
	}
	got, order, err := readCab(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range files {
		if order[i] != f.Name || !bytes.Equal(got[f.Name], f.File.Data) {
			t.Errorf("%s: %d bytes back", f.Name, len(got[f.Name]))
		}
	}
	// A corrupted block fails its checksum.
	bad := append([]byte(nil), b.Bytes()...)
	bad[len(bad)-3] ^= 0xFF
	if _, _, err := readCab(bad); err == nil {
		t.Error("a corrupted block read back")
	}
}

func TestMSIShortName(t *testing.T) {
	used := map[string]bool{}
	for _, c := range [][2]string{
		{"app.exe", "app.exe"},
		{"Counter.exe", "Counter.exe"},
		{"Counter Two.exe", "COUNTE~1.EXE"},
		{"Counter Three.exe", "COUNTE~2.EXE"},
		{"asuka-app.json", "ASUKAA~1.JSO"},
		{"assets", "assets"},
		{".hidden", "HIDDEN~1"},
	} {
		if got := msiShortName(c[0], used); got != c[1] {
			t.Errorf("%q: %q, want %q", c[0], got, c[1])
		}
	}
}

func TestMSIVersion(t *testing.T) {
	for in, want := range map[string]string{"1.2": "1.2.0", "1.2.3-beta.1": "1.2.3", "255.255.65535": "255.255.65535", "2": "2.0.0"} {
		if got, err := MSIVersion(in); got != want || err != nil {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"256.0.0", "1.256", "1.0.65536", "x"} {
		if _, err := MSIVersion(in); err == nil {
			t.Errorf("%q: no error", in)
		}
	}
}

// fakePE is a PE file's start with a VS_FIXEDFILEINFO of version v.
func fakePE(v [4]uint16) []byte {
	b := []byte("MZ" + strings.Repeat("\x00", 62))
	b = append(b, 0xBD, 0x04, 0xEF, 0xFE, 0, 0, 1, 0)
	b = binary.LittleEndian.AppendUint32(b, uint32(v[0])<<16|uint32(v[1]))
	b = binary.LittleEndian.AppendUint32(b, uint32(v[2])<<16|uint32(v[3]))
	return append(b, make([]byte, 40)...)
}

// The package read back: its summary (the platform, the schema, the
// package code), the product's properties, a component a file, the
// cabinet holding them by their keys in their sequence, the shortcut with
// its AppUserModelID, the registry's values, the major upgrade.
func TestMSI(t *testing.T) {
	dir := t.TempDir()
	m := &MSI{
		ProductName: "Notes", Manufacturer: "Example Inc.", Version: "1.2.3-beta.1", Release: "7",
		UpgradeCode: "{12345678-1234-1234-1234-123456789abc}", Arch: "arm64", Folder: "Notes",
		Files: []File{
			{Path: "Notes.exe", Data: fakePE([4]uint16{1, 2, 3, 7})},
			{Path: "asuka-app.json", Data: []byte(`{"name":"Notes"}`)},
			{Path: "assets/img/logo.png", Data: []byte("png")},
			{Path: "assets/a.txt", Data: []byte("a")},
		},
		Exe: "Notes.exe", Icon: []byte("ico"), Description: "Write things down", Homepage: "https://example.com",
		AppUserModelID: "com.example.notes", ToastActivator: "{AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE}",
		Registry: []MSIRegistry{
			{Key: `Software\Classes\notes`, Remove: true},
			{Key: `Software\Classes\notes`, Value: "URL:Notes"},
			{Key: `Software\Classes\notes`, Name: "URL Protocol"},
			{Key: `Software\Classes\notes\shell\open\command`, Value: `"` + MSIFileRef("Notes.exe") + `" "%1"`},
			{Key: `Software\Classes\notes`, Name: "count", Value: "#1"},
		},
		RememberKey: `Software\Example Inc.\Notes`,
		Time:        time.Date(2026, 3, 4, 5, 6, 8, 0, time.UTC),
	}
	out := filepath.Join(dir, "notes.msi")
	if err := WriteMSI(m, out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	r, err := ReadMSI(b)
	if err != nil {
		t.Fatal(err)
	}
	if r.Codepage != 1252 {
		t.Errorf("codepage %d", r.Codepage)
	}
	s := r.Summary
	if s[pidTemplate] != "Arm64;1033" || s[pidPages] != 500 || s[pidWords] != 2 || s[pidSubject] != "Notes" || s[pidAuthor] != "Example Inc." || s[pidCodepage] != 1252 {
		t.Errorf("summary %v", s)
	}
	if pc, _ := s[pidRevision].(string); !ValidGUID(pc) {
		t.Errorf("package code %q", pc)
	}
	prop := map[string]any{}
	for _, row := range r.Tables["Property"].Rows {
		prop[row[0].(string)] = row[1]
	}
	if prop["ProductVersion"] != "1.2.3" || prop["ALLUSERS"] != "1" || prop["UpgradeCode"] != "{12345678-1234-1234-1234-123456789ABC}" ||
		prop["ProductCode"] != MSIProductCode(m) || prop["ARPPRODUCTICON"] != "app.ico" || prop["ARPURLINFOABOUT"] != "https://example.com" {
		t.Errorf("properties %v", prop)
	}
	// Another release, another product: a major upgrade replaces it.
	m2 := *m
	m2.Release = "8"
	if MSIProductCode(&m2) == MSIProductCode(m) {
		t.Error("another release, the same product code")
	}
	files := r.Tables["File"]
	if len(files.Rows) != 4 {
		t.Fatalf("files %v", files.Rows)
	}
	cabFiles, order, err := readCab(r.Streams["app.cab"])
	if err != nil {
		t.Fatal(err)
	}
	seq := map[int]string{}
	for _, row := range files.Rows {
		seq[row[7].(int)] = row[0].(string)
		if row[0] == msiFileKey("Notes.exe") {
			if row[2] != "NOTES~1.EXE|Notes.exe" && row[2] != "Notes.exe" || row[4] != "1.2.3.7" {
				t.Errorf("the executable's row %v", row)
			}
		}
	}
	for i, name := range order {
		if seq[i+1] != name {
			t.Errorf("the cabinet's file %d is %s, the sequence's %s", i+1, name, seq[i+1])
		}
	}
	for _, f := range m.Files {
		if !bytes.Equal(cabFiles[msiFileKey(f.Path)], f.Data) {
			t.Errorf("%s isn't in the cabinet", f.Path)
		}
	}
	dirs := map[string][]any{}
	for _, row := range r.Tables["Directory"].Rows {
		dirs[row[0].(string)] = row
	}
	if d := dirs[msiDirKey("assets/img")]; d == nil || d[1] != msiDirKey("assets") || d[2] != "img" {
		t.Errorf("assets/img: %v", d)
	}
	if d := dirs["INSTALLDIR"]; d[1] != "ProgramFiles64Folder" || d[2] != "Notes" {
		t.Errorf("INSTALLDIR: %v", d)
	}
	if len(r.Tables["Component"].Rows) != 4 {
		t.Errorf("components %v", r.Tables["Component"].Rows)
	}
	for _, row := range r.Tables["Component"].Rows {
		if !ValidGUID(row[1].(string)) || row[3] != msiComponent64 {
			t.Errorf("component %v", row)
		}
	}
	if sc := r.Tables["Shortcut"].Rows; len(sc) != 1 || sc[0][4] != "[#"+msiFileKey("Notes.exe")+"]" || sc[0][1] != "ProgramMenuFolder" {
		t.Errorf("shortcuts %v", sc)
	}
	if sp := r.Tables["MsiShortcutProperty"].Rows; len(sp) != 2 {
		t.Errorf("shortcut properties %v", sp)
	}
	reg := map[string][]any{}
	for _, row := range r.Tables["Registry"].Rows {
		reg[row[0].(string)] = row
	}
	if reg["reg0001"][3] != "-" || reg["reg0003"][3] != "URL Protocol" || reg["reg0003"][4] != nil || reg["reg0005"][4] != "##1" ||
		reg["reg0004"][4] != `"[#`+msiFileKey("Notes.exe")+`]" "%1"` || reg["regInstallDir"][4] != "[INSTALLDIR]" || reg["regInstallDir"][1] != 2 {
		t.Errorf("registry %v", reg)
	}
	if ic := r.Tables["Icon"].Rows; len(ic) != 1 || string(ic[0][1].([]byte)) != "ico" {
		t.Errorf("icon %v", ic)
	}
	up := r.Tables["Upgrade"].Rows
	if len(up) != 2 {
		t.Fatalf("upgrade %v", up)
	}
	exec := map[string]int{}
	for _, row := range r.Tables["InstallExecuteSequence"].Rows {
		exec[row[0].(string)] = row[2].(int)
	}
	if !(exec["FindRelatedProducts"] < exec["LaunchConditions"] && exec["InstallValidate"] < exec["RemoveExistingProducts"] &&
		exec["RemoveExistingProducts"] < exec["InstallInitialize"] && exec["InstallFiles"] < exec["InstallFinalize"]) {
		t.Errorf("the sequence %v", exec)
	}
	if len(r.Streams) != 1 {
		t.Errorf("streams besides the tables': %d, want the cabinet", len(r.Streams))
	}

	installed, err := r.Files()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range m.Files {
		if !bytes.Equal(installed[f.Path], f.Data) {
			t.Errorf("%s doesn't install where it was: %v", f.Path, len(installed))
		}
	}

	// Words Windows-1252 doesn't have: UTF-8.
	m3 := *m
	m3.ProductName = "カウンター"
	if err := WriteMSI(&m3, out); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(out)
	r, err = ReadMSI(b)
	if err != nil {
		t.Fatal(err)
	}
	if r.Codepage != 65001 || r.Summary[pidSubject] != "カウンター" || r.Summary[pidCodepage] != 65001 {
		t.Errorf("codepage %d, subject %v", r.Codepage, r.Summary[pidSubject])
	}

	bad := *m
	bad.UpgradeCode = "nope"
	if err := WriteMSI(&bad, out); err == nil {
		t.Error("an upgrade code that isn't a GUID")
	}
	bad = *m
	bad.Exe = "Other.exe"
	if err := WriteMSI(&bad, out); err == nil {
		t.Error("an executable that isn't there")
	}
}
