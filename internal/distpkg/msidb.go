package distpkg

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// An MSI database (a Windows Installer package's) is a compound file
// whose streams are its tables: _StringPool and _StringData, every
// string of the database once (a table refers to a string by its index,
// two bytes or three); _Tables and _Columns, the tables' names and their
// columns' names and types; and each table's rows, a column at a time,
// sorted by their keys. A binary column's value is a stream of its own,
// named for its table and its row's keys (Icon.app.ico). A stream's name
// is compressed into MSI's base64 (two characters of [0-9A-Za-z._] in one
// UTF-16 code unit, from U+3800), a table's after U+4840. Beside them is
// \x05SummaryInformation, an OLE property set: its title, product,
// platform and languages, package code and schema. This is the format as
// Wine's msi.dll and msitools read and write it, and Windows Installer
// runs it.

// MSIColumn is a column: its name, its type as the SDK's schema writes
// it (s72: a string of 72 characters at most, S nullable, l and L
// localizable; i2 and i4 integers, I nullable; v0 a binary stream), and
// whether it's of the table's key.
type MSIColumn struct {
	Name string
	Type string
	Key  bool
}

// The column types' bits, as _Columns has them (msidefs.h's icd*).
const (
	msiColValid       = 0x0100
	msiColLocalizable = 0x0200
	msiColShort       = 0x0400 // with icdObject, a string; alone, a 2-byte integer
	msiColObject      = 0x0800
	msiColNullable    = 0x1000
	msiColKey         = 0x2000
)

// bits is the column's type in _Columns.
func (c MSIColumn) bits() (int, error) {
	if len(c.Type) < 2 {
		return 0, fmt.Errorf("column %s: type %q", c.Name, c.Type)
	}
	size, err := strconv.Atoi(c.Type[1:])
	if err != nil || size < 0 || size > 255 {
		return 0, fmt.Errorf("column %s: type %q", c.Name, c.Type)
	}
	t := msiColValid
	switch c.Type[0] {
	case 's', 'S':
		t |= msiColObject | msiColShort | size
	case 'l', 'L':
		t |= msiColObject | msiColShort | msiColLocalizable | size
	case 'i', 'I':
		switch size {
		case 2:
			t |= msiColShort | 2
		case 4:
			t |= 4
		default:
			return 0, fmt.Errorf("column %s: type %q", c.Name, c.Type)
		}
	case 'v', 'V':
		t |= msiColObject
	default:
		return 0, fmt.Errorf("column %s: type %q", c.Name, c.Type)
	}
	if c.Type[0] >= 'A' && c.Type[0] <= 'Z' {
		t |= msiColNullable
	}
	if c.Key {
		t |= msiColKey
	}
	return t, nil
}

func (c MSIColumn) kind() byte {
	switch c.Type[0] {
	case 's', 'S', 'l', 'L':
		return 's'
	case 'v', 'V':
		return 'v'
	}
	return c.Type[0] | 0x20
}

func (c MSIColumn) nullable() bool { return c.Type[0] >= 'A' && c.Type[0] <= 'Z' }

// MSITable is a table and its rows: each value nil (null), an int, a
// string ("" is null, as in every MSI) or, in a binary column, []byte.
type MSITable struct {
	Name    string
	Columns []MSIColumn
	Rows    [][]any
}

// msiSummary is the package's summary information.
type msiSummary struct {
	Codepage    int
	Title       string
	Subject     string
	Author      string
	Keywords    string
	Comments    string
	Template    string // platform;languages: x64;1033
	PackageCode string // {GUID}
	Created     time.Time
	Schema      int // the installer's version it needs, times 100
	WordCount   int // the source's: 2, compressed, long names
	AppName     string
	Security    int
}

// msiDatabase is what an MSI holds.
type msiDatabase struct {
	Codepage int // 1252, or 65001
	Tables   []*MSITable
	// Streams are streams of their own (an embedded cabinet), by their
	// names before encoding.
	Streams map[string][]byte
	Summary msiSummary
}

// msiStreamName is a stream's name as the compound file has it: MSI's
// compression of [0-9A-Za-z._] two characters a code unit, a table's
// after U+4840.
func msiStreamName(name string, table bool) string {
	mime := func(c rune) int {
		switch {
		case c >= '0' && c <= '9':
			return int(c - '0')
		case c >= 'A' && c <= 'Z':
			return int(c-'A') + 10
		case c >= 'a' && c <= 'z':
			return int(c-'a') + 36
		case c == '.':
			return 62
		case c == '_':
			return 63
		}
		return -1
	}
	var out []rune
	if table {
		out = append(out, 0x4840)
	}
	in := []rune(name)
	for i := 0; i < len(in); i++ {
		c := in[i]
		m := mime(c)
		if m < 0 {
			out = append(out, c)
			continue
		}
		if i+1 < len(in) {
			if n := mime(in[i+1]); n >= 0 {
				out = append(out, rune(0x3800+m+n<<6))
				i++
				continue
			}
		}
		out = append(out, rune(0x4800+m))
	}
	return string(out)
}

// msiDecodeStreamName undoes msiStreamName, reporting whether it's a
// table's.
func msiDecodeStreamName(s string) (string, bool) {
	const set = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._"
	var b strings.Builder
	table := false
	for i, c := range []rune(s) {
		switch {
		case i == 0 && c == 0x4840:
			table = true
		case c >= 0x3800 && c < 0x4800:
			c -= 0x3800
			b.WriteByte(set[c&0x3f])
			b.WriteByte(set[c>>6&0x3f])
		case c >= 0x4800 && c < 0x4840:
			b.WriteByte(set[c-0x4800])
		default:
			b.WriteRune(c)
		}
	}
	return b.String(), table
}

// cp1252 are Windows-1252's characters from 0x80 to 0x9F (0: none).
var cp1252 = [32]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
}

// encode1252 is s in Windows-1252, and whether it can be.
func encode1252(s string) ([]byte, bool) {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r < 0x80 || r >= 0xA0 && r <= 0xFF:
			out = append(out, byte(r))
		default:
			found := false
			for i, c := range cp1252 {
				if c == r && c != 0 {
					out = append(out, byte(0x80+i))
					found = true
					break
				}
			}
			if !found {
				return nil, false
			}
		}
	}
	return out, true
}

func decode1252(b []byte) string {
	var s strings.Builder
	for _, c := range b {
		if c >= 0x80 && c < 0xA0 && cp1252[c-0x80] != 0 {
			s.WriteRune(cp1252[c-0x80])
		} else {
			s.WriteRune(rune(c))
		}
	}
	return s.String()
}

// msiCodepage is the codepage the database's strings are in: Windows-1252
// when they all are, else UTF-8 (65001, as WiX's packages are by default:
// Windows Installer reads it, and the package has no dialogs whose
// fonts would need another).
func msiCodepage(strs []string) int {
	for _, s := range strs {
		if _, ok := encode1252(s); !ok {
			return 65001
		}
	}
	return 1252
}

func msiEncode(s string, codepage int) []byte {
	if codepage == 1252 {
		if b, ok := encode1252(s); ok {
			return b
		}
	}
	return []byte(s)
}

// msiInstallerCLSID is an installer package's root storage's class.
var msiInstallerCLSID = [16]byte{0x84, 0x10, 0x0C, 0x00, 0x00, 0x00, 0x00, 0x00, 0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}

// streams are the database's compound file's streams.
func (db *msiDatabase) streams() ([]cfbStream, error) {
	// Every string, counted: the tables' names, the columns', the values.
	refs := map[string]int{}
	add := func(s string) {
		if s != "" {
			refs[s]++
		}
	}
	for _, t := range db.Tables {
		add(t.Name) // _Tables
		for _, c := range t.Columns {
			add(t.Name) // _Columns' Table
			add(c.Name)
			if c.Key && c.kind() == 'v' {
				return nil, fmt.Errorf("%s.%s: a binary column can't be a key", t.Name, c.Name)
			}
		}
		for _, r := range t.Rows {
			if len(r) != len(t.Columns) {
				return nil, fmt.Errorf("%s: a row of %d values, %d columns", t.Name, len(r), len(t.Columns))
			}
			for i, v := range r {
				c := t.Columns[i]
				switch x := v.(type) {
				case nil:
				case string:
					if c.kind() != 's' {
						return nil, fmt.Errorf("%s.%s: a string %q", t.Name, c.Name, x)
					}
					add(x)
				case int:
					if c.kind() != 'i' {
						return nil, fmt.Errorf("%s.%s: a number %d", t.Name, c.Name, x)
					}
				case []byte:
					if c.kind() != 'v' {
						return nil, fmt.Errorf("%s.%s: binary data", t.Name, c.Name)
					}
				default:
					return nil, fmt.Errorf("%s.%s: a %T", t.Name, c.Name, v)
				}
				if (v == nil || v == "") && !c.nullable() && c.kind() != 'v' {
					return nil, fmt.Errorf("%s.%s can't be null", t.Name, c.Name)
				}
				if s, ok := v.(string); ok && c.kind() == 's' {
					if n, _ := strconv.Atoi(c.Type[1:]); n > 0 && utf8.RuneCountInString(s) > n {
						return nil, fmt.Errorf("%s.%s: %q is over %d characters", t.Name, c.Name, s, n)
					}
				}
			}
		}
	}
	var all []string
	for s := range refs {
		all = append(all, s)
	}
	cp := db.Codepage
	if cp == 0 {
		cp = msiCodepage(all)
	}
	// The strings' indexes in their order, so that a table's rows sorted
	// by their keys' indexes (as msi.dll and Wine keep them) are sorted
	// by the keys' text too.
	sort.Slice(all, func(i, j int) bool { return bytes.Compare(msiEncode(all[i], cp), msiEncode(all[j], cp)) < 0 })
	id := map[string]int{}
	for i, s := range all {
		id[s] = i + 1
	}
	long := len(all) > 0xFFFF
	if len(all) > 0xFFFFFF {
		return nil, errors.New("distpkg: too many strings for an MSI")
	}
	le := binary.LittleEndian
	var pool, data bytes.Buffer
	head := uint32(cp)
	if long {
		head |= 0x80000000
	}
	binary.Write(&pool, le, head)
	for _, s := range all {
		b := msiEncode(s, cp)
		n := refs[s]
		if n > 0xFFFF {
			n = 0xFFFF
		}
		if len(b) > 0xFFFF {
			binary.Write(&pool, le, uint16(0))
			binary.Write(&pool, le, uint16(n))
			binary.Write(&pool, le, uint32(len(b)))
		} else {
			binary.Write(&pool, le, uint16(len(b)))
			binary.Write(&pool, le, uint16(n))
		}
		data.Write(b)
	}
	out := []cfbStream{
		{Name: msiStreamName("_StringPool", true), Data: pool.Bytes()},
		{Name: msiStreamName("_StringData", true), Data: data.Bytes()},
	}
	strBytes := 2
	if long {
		strBytes = 3
	}
	// The raw value a column stores.
	raw := func(c MSIColumn, v any) uint32 {
		switch x := v.(type) {
		case nil:
			return 0
		case string:
			return uint32(id[x])
		case []byte:
			return 1
		case int:
			if c.Type[1:] == "2" {
				return uint32(uint16(int16(x)) ^ 0x8000)
			}
			return uint32(int32(x)) ^ 0x80000000
		}
		return 0
	}
	width := func(c MSIColumn) int {
		switch c.kind() {
		case 's':
			return strBytes
		case 'v':
			return 2
		}
		if c.Type[1:] == "2" {
			return 2
		}
		return 4
	}
	encodeTable := func(name string, cols []MSIColumn, rows [][]any) ([]byte, error) {
		keys := 0
		for keys < len(cols) && cols[keys].Key {
			keys++
		}
		for _, c := range cols[keys:] {
			if c.Key {
				return nil, fmt.Errorf("%s: its key columns aren't its first", name)
			}
		}
		sorted := append([][]any(nil), rows...)
		sort.SliceStable(sorted, func(i, j int) bool {
			for k := 0; k < keys; k++ {
				a, b := raw(cols[k], sorted[i][k]), raw(cols[k], sorted[j][k])
				if a != b {
					return a < b
				}
			}
			return false
		})
		for i := 1; i < len(sorted); i++ {
			same := keys > 0
			for k := 0; k < keys && same; k++ {
				same = raw(cols[k], sorted[i][k]) == raw(cols[k], sorted[i-1][k])
			}
			if same {
				return nil, fmt.Errorf("%s: two rows with the key %v", name, sorted[i][:keys])
			}
		}
		var b bytes.Buffer
		for ci, c := range cols {
			for _, r := range sorted {
				v := raw(c, r[ci])
				switch width(c) {
				case 2:
					binary.Write(&b, le, uint16(v))
				case 3:
					binary.Write(&b, le, uint16(v))
					b.WriteByte(byte(v >> 16))
				case 4:
					binary.Write(&b, le, v)
				}
			}
		}
		return b.Bytes(), nil
	}
	var tables, columns [][]any
	for _, t := range db.Tables {
		tables = append(tables, []any{t.Name})
		for i, c := range t.Columns {
			bits, err := c.bits()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", t.Name, err)
			}
			columns = append(columns, []any{t.Name, i + 1, c.Name, bits})
		}
		b, err := encodeTable(t.Name, t.Columns, t.Rows)
		if err != nil {
			return nil, err
		}
		if len(t.Rows) > 0 {
			out = append(out, cfbStream{Name: msiStreamName(t.Name, true), Data: b})
		}
		// Each binary value, a stream named for its row's keys.
		for _, r := range t.Rows {
			for i, c := range t.Columns {
				v, ok := r[i].([]byte)
				if !ok || c.kind() != 'v' {
					continue
				}
				name := t.Name
				for k, kc := range t.Columns {
					if !kc.Key {
						continue
					}
					switch x := r[k].(type) {
					case string:
						name += "." + x
					case int:
						name += "." + strconv.Itoa(x)
					}
				}
				out = append(out, cfbStream{Name: msiStreamName(name, false), Data: v})
			}
		}
	}
	tb, err := encodeTable("_Tables", []MSIColumn{{"Name", "s64", true}}, tables)
	if err != nil {
		return nil, err
	}
	cb, err := encodeTable("_Columns", []MSIColumn{{"Table", "s64", true}, {"Number", "i2", true}, {"Name", "s64", false}, {"Type", "i2", false}}, columns)
	if err != nil {
		return nil, err
	}
	out = append(out, cfbStream{Name: msiStreamName("_Tables", true), Data: tb}, cfbStream{Name: msiStreamName("_Columns", true), Data: cb})
	var names []string
	for n := range db.Streams {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		out = append(out, cfbStream{Name: msiStreamName(n, false), Data: db.Streams[n]})
	}
	s := db.Summary
	s.Codepage = cp
	out = append(out, cfbStream{Name: "\x05SummaryInformation", Data: s.encode()})
	return out, nil
}

// The summary information's property IDs and types.
const (
	pidCodepage = 1
	pidTitle    = 2
	pidSubject  = 3
	pidAuthor   = 4
	pidKeywords = 5
	pidComments = 6
	pidTemplate = 7
	pidRevision = 9
	pidCreated  = 12
	pidSaved    = 13
	pidPages    = 14
	pidWords    = 15
	pidAppName  = 18
	pidSecurity = 19

	vtI2       = 2
	vtI4       = 3
	vtLPSTR    = 30
	vtFILETIME = 64
)

// encode is the \x05SummaryInformation stream: a property set of one
// section, FMTID_SummaryInformation's.
func (s msiSummary) encode() []byte {
	le := binary.LittleEndian
	type prop struct {
		id  uint32
		val []byte
	}
	var props []prop
	i2 := func(id uint32, v int) {
		b := make([]byte, 8)
		le.PutUint32(b, vtI2)
		le.PutUint16(b[4:], uint16(v))
		props = append(props, prop{id, b})
	}
	i4 := func(id uint32, v int) {
		b := make([]byte, 8)
		le.PutUint32(b, vtI4)
		le.PutUint32(b[4:], uint32(v))
		props = append(props, prop{id, b})
	}
	str := func(id uint32, v string) {
		if v == "" {
			return
		}
		e := append(msiEncode(v, s.Codepage), 0)
		b := make([]byte, 8, 8+len(e)+3)
		le.PutUint32(b, vtLPSTR)
		le.PutUint32(b[4:], uint32(len(e)))
		b = append(b, e...)
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
		props = append(props, prop{id, b})
	}
	ft := func(id uint32, t time.Time) {
		if t.IsZero() {
			return
		}
		// 100 ns since 1601.
		v := uint64(t.UTC().Unix()+11644473600)*10000000 + uint64(t.Nanosecond()/100)
		b := make([]byte, 12)
		le.PutUint32(b, vtFILETIME)
		le.PutUint64(b[4:], v)
		props = append(props, prop{id, b})
	}
	i2(pidCodepage, s.Codepage)
	str(pidTitle, s.Title)
	str(pidSubject, s.Subject)
	str(pidAuthor, s.Author)
	str(pidKeywords, s.Keywords)
	str(pidComments, s.Comments)
	str(pidTemplate, s.Template)
	str(pidRevision, s.PackageCode)
	ft(pidCreated, s.Created)
	ft(pidSaved, s.Created)
	i4(pidPages, s.Schema)
	i4(pidWords, s.WordCount)
	str(pidAppName, s.AppName)
	i4(pidSecurity, s.Security)

	var sec bytes.Buffer
	offset := 8 + 8*len(props)
	binary.Write(&sec, le, uint32(0)) // the size, below
	binary.Write(&sec, le, uint32(len(props)))
	for _, p := range props {
		binary.Write(&sec, le, p.id)
		binary.Write(&sec, le, uint32(offset))
		offset += len(p.val)
	}
	for _, p := range props {
		sec.Write(p.val)
	}
	sb := sec.Bytes()
	le.PutUint32(sb, uint32(len(sb)))

	var out bytes.Buffer
	binary.Write(&out, le, uint16(0xFFFE))
	binary.Write(&out, le, uint16(0))
	binary.Write(&out, le, uint32(0x00020006)) // Win32, 6.0
	out.Write(make([]byte, 16))
	binary.Write(&out, le, uint32(1))
	// FMTID_SummaryInformation, {F29F85E0-4FF9-1068-AB91-08002B27B3D9}.
	out.Write([]byte{0xE0, 0x85, 0x9F, 0xF2, 0xF9, 0x4F, 0x68, 0x10, 0xAB, 0x91, 0x08, 0x00, 0x2B, 0x27, 0xB3, 0xD9})
	binary.Write(&out, le, uint32(48))
	out.Write(sb)
	return out.Bytes()
}

// MSIRead is an MSI read back: its tables' rows (strings, ints, nil, or
// the binary streams' bytes), their columns' types, its other streams
// and its summary's properties: what the tests check one by.
type MSIRead struct {
	Codepage int
	Tables   map[string]*MSITable
	Streams  map[string][]byte
	Summary  map[int]any
}

// Files are the package's files by where they install, relative to its
// folder (INSTALLDIR), slash-separated, from its embedded cabinet.
func (r *MSIRead) Files() (map[string][]byte, error) {
	cab, _, err := readCab(r.Streams["app.cab"])
	if err != nil {
		return nil, err
	}
	dirs := map[string][2]string{} // a directory's parent and name
	if t := r.Tables["Directory"]; t != nil {
		for _, row := range t.Rows {
			parent, _ := row[1].(string)
			name, _ := row[2].(string)
			if _, long, ok := strings.Cut(name, "|"); ok {
				name = long
			}
			dirs[row[0].(string)] = [2]string{parent, name}
		}
	}
	where := func(d string) string {
		var parts []string
		for d != "INSTALLDIR" && d != "" {
			parts = append([]string{dirs[d][1]}, parts...)
			d = dirs[d][0]
		}
		return strings.Join(parts, "/")
	}
	compDir := map[string]string{}
	if t := r.Tables["Component"]; t != nil {
		for _, row := range t.Rows {
			compDir[row[0].(string)] = row[2].(string)
		}
	}
	out := map[string][]byte{}
	if t := r.Tables["File"]; t != nil {
		for _, row := range t.Rows {
			name := row[2].(string)
			if _, long, ok := strings.Cut(name, "|"); ok {
				name = long
			}
			p := path.Join(where(compDir[row[1].(string)]), name)
			data, ok := cab[row[0].(string)]
			if !ok {
				return nil, fmt.Errorf("%s isn't in the cabinet", p)
			}
			out[p] = data
		}
	}
	return out, nil
}

// ReadMSI reads an MSI back.
func ReadMSI(b []byte) (*MSIRead, error) {
	streams, clsid, err := readCFB(b)
	if err != nil {
		return nil, err
	}
	if clsid != msiInstallerCLSID {
		return nil, errors.New("not an installer package's class")
	}
	r := &MSIRead{Tables: map[string]*MSITable{}, Streams: map[string][]byte{}}
	byName := map[string][]byte{}
	for n, d := range streams {
		if n == "\x05SummaryInformation" {
			r.Summary, err = readSummary(d)
			if err != nil {
				return nil, err
			}
			continue
		}
		name, table := msiDecodeStreamName(n)
		if table {
			byName[name] = d
		} else {
			r.Streams[name] = d
		}
	}
	le := binary.LittleEndian
	pool, sdata := byName["_StringPool"], byName["_StringData"]
	if len(pool) < 4 {
		return nil, errors.New("no string pool")
	}
	head := le.Uint32(pool)
	r.Codepage = int(head &^ 0x80000000)
	strBytes := 2
	if head&0x80000000 != 0 {
		strBytes = 3
	}
	strs := []string{""}
	off := 0
	for i := 4; i+4 <= len(pool); {
		n, refs := int(le.Uint16(pool[i:])), le.Uint16(pool[i+2:])
		i += 4
		if n == 0 && refs != 0 {
			n = int(le.Uint32(pool[i:]))
			i += 4
		}
		if off+n > len(sdata) {
			return nil, errors.New("string data short")
		}
		s := sdata[off : off+n]
		off += n
		if r.Codepage == 1252 {
			strs = append(strs, decode1252(s))
		} else {
			strs = append(strs, string(s))
		}
	}
	str := func(i uint32) (any, error) {
		if i == 0 {
			return nil, nil
		}
		if int(i) >= len(strs) {
			return nil, fmt.Errorf("string %d of %d", i, len(strs))
		}
		return strs[i], nil
	}
	read := func(name string, cols []MSIColumn) ([][]any, error) {
		d := byName[name]
		w := 0
		for _, c := range cols {
			switch {
			case c.kind() == 's':
				w += strBytes
			case c.kind() == 'v' || c.Type[1:] == "2":
				w += 2
			default:
				w += 4
			}
		}
		if w == 0 || len(d)%w != 0 {
			return nil, fmt.Errorf("%s: %d bytes, rows of %d", name, len(d), w)
		}
		n := len(d) / w
		rows := make([][]any, n)
		for i := range rows {
			rows[i] = make([]any, len(cols))
		}
		at := 0
		for ci, c := range cols {
			for ri := 0; ri < n; ri++ {
				switch {
				case c.kind() == 's':
					v := uint32(le.Uint16(d[at:]))
					if strBytes == 3 {
						v |= uint32(d[at+2]) << 16
					}
					s, err := str(v)
					if err != nil {
						return nil, fmt.Errorf("%s.%s: %w", name, c.Name, err)
					}
					rows[ri][ci] = s
					at += strBytes
				case c.kind() == 'v' || c.Type[1:] == "2":
					v := le.Uint16(d[at:])
					if c.kind() == 'v' {
						if v != 0 {
							rows[ri][ci] = []byte{}
						}
					} else if v != 0 {
						rows[ri][ci] = int(int16(v ^ 0x8000))
					}
					at += 2
				default:
					if v := le.Uint32(d[at:]); v != 0 {
						rows[ri][ci] = int(int32(v ^ 0x80000000))
					}
					at += 4
				}
			}
		}
		return rows, nil
	}
	tables, err := read("_Tables", []MSIColumn{{"Name", "s64", true}})
	if err != nil {
		return nil, err
	}
	cols, err := read("_Columns", []MSIColumn{{"Table", "s64", true}, {"Number", "i2", true}, {"Name", "s64", false}, {"Type", "i2", false}})
	if err != nil {
		return nil, err
	}
	for _, t := range tables {
		name, _ := t[0].(string)
		tab := &MSITable{Name: name}
		for _, c := range cols {
			if c[0] != name {
				continue
			}
			bits := c[3].(int) & 0xFFFF
			col := MSIColumn{Name: c[2].(string), Key: bits&msiColKey != 0}
			size := strconv.Itoa(bits & 0xFF)
			switch {
			case bits&^msiColNullable&^msiColKey == msiColObject|msiColValid:
				col.Type = "v0"
			case bits&msiColObject != 0 && bits&msiColLocalizable != 0:
				col.Type = "l" + size
			case bits&msiColObject != 0:
				col.Type = "s" + size
			default:
				col.Type = "i" + size
			}
			if bits&msiColNullable != 0 {
				col.Type = strings.ToUpper(col.Type[:1]) + col.Type[1:]
			}
			tab.Columns = append(tab.Columns, col)
		}
		if tab.Rows, err = read(name, tab.Columns); err != nil {
			if len(byName[name]) == 0 {
				tab.Rows, err = nil, nil
			} else {
				return nil, err
			}
		}
		// The binary values, from their streams.
		for _, row := range tab.Rows {
			for i, c := range tab.Columns {
				if c.kind() != 'v' || row[i] == nil {
					continue
				}
				sname := name
				for k, kc := range tab.Columns {
					if kc.Key {
						sname += "." + fmt.Sprint(row[k])
					}
				}
				row[i] = r.Streams[sname]
				delete(r.Streams, sname)
			}
		}
		r.Tables[name] = tab
	}
	return r, nil
}

func readSummary(b []byte) (map[int]any, error) {
	le := binary.LittleEndian
	if len(b) < 48 || le.Uint16(b) != 0xFFFE {
		return nil, errors.New("not a property set")
	}
	off := int(le.Uint32(b[44:]))
	if off+8 > len(b) {
		return nil, errors.New("bad section")
	}
	sec := b[off:]
	n := int(le.Uint32(sec[4:]))
	out := map[int]any{}
	cp := 1252
	for pass := 0; pass < 2; pass++ {
		for i := 0; i < n; i++ {
			id, at := int(le.Uint32(sec[8+8*i:])), int(le.Uint32(sec[12+8*i:]))
			if at+8 > len(sec) {
				return nil, errors.New("bad property")
			}
			switch le.Uint32(sec[at:]) {
			case vtI2:
				out[id] = int(int16(le.Uint16(sec[at+4:])))
				if id == pidCodepage {
					cp = int(le.Uint16(sec[at+4:])) // 65001 too
					out[id] = cp
				}
			case vtI4:
				out[id] = int(int32(le.Uint32(sec[at+4:])))
			case vtLPSTR:
				l := int(le.Uint32(sec[at+4:]))
				s := bytes.TrimRight(sec[at+8:at+8+l], "\x00")
				if cp == 1252 {
					out[id] = decode1252(s)
				} else {
					out[id] = string(s)
				}
			case vtFILETIME:
				v := le.Uint64(sec[at+4:])
				out[id] = time.Unix(int64(v/10000000)-11644473600, int64(v%10000000)*100).UTC()
			}
		}
	}
	return out, nil
}
