package distpkg

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
	"unicode"
	"unicode/utf16"
)

// A compound file (MS-CFB, "structured storage", OLE2's) is a little
// file system in a file: 512-byte sectors, a FAT chaining them (its own
// sectors listed in the header and, past 109 of them, in DIFAT sectors),
// a directory of 128-byte entries (a red-black tree of each storage's
// children by name), and streams under 4096 bytes kept a 64-byte mini
// sector at a time in the mini stream, which the root entry holds, with
// a mini FAT of its own. An MSI is one: its tables, string pool, summary
// information and cabinet are streams of the root storage.
//
// writeCFB writes one of version 3 (512-byte sectors, as msi.dll and
// makemsi write) with streams at its root only, laid out in order, each
// chain contiguous: the FAT and the DIFAT first (as msi.dll writes them;
// osslsigncode refuses a directory at sector 0), then the directory, the
// mini FAT, the mini stream and the big streams.

const (
	cfbSector     = 512
	cfbMiniSector = 64
	cfbMiniCutoff = 4096
	cfbEntries    = cfbSector / 128 // directory entries a sector
	cfbFATEntries = cfbSector / 4
	cfbHeaderFAT  = 109 // FAT sectors the header lists

	cfbFree       = 0xFFFFFFFF
	cfbEndOfChain = 0xFFFFFFFE
	cfbFATSect    = 0xFFFFFFFD
	cfbDIFSect    = 0xFFFFFFFC
	cfbNoStream   = 0xFFFFFFFF
)

// A cfbStream is a stream of the root storage: its name (at most 31
// UTF-16 code units) and its contents.
type cfbStream struct {
	Name string
	Data []byte
}

// cfbName16 is a name as the directory has it, in UTF-16.
func cfbName16(name string) []uint16 { return utf16.Encode([]rune(name)) }

// cfbLess orders names as a storage's tree does: the shorter first, then
// by their code units in upper case.
func cfbLess(a, b []uint16) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	for i := range a {
		x, y := cfbUpper(a[i]), cfbUpper(b[i])
		if x != y {
			return x < y
		}
	}
	return false
}

func cfbUpper(c uint16) uint16 {
	if c >= 0xD800 && c < 0xE000 {
		return c
	}
	u := unicode.ToUpper(rune(c))
	if u > 0xFFFF {
		return c
	}
	return uint16(u)
}

// writeCFB writes the compound file of streams, its root storage's CLSID
// clsid, to w.
func writeCFB(w io.Writer, clsid [16]byte, streams []cfbStream) error {
	type entry struct {
		name        []uint16
		data        []byte
		left, right uint32
		start       uint32
	}
	entries := make([]*entry, len(streams))
	seen := map[string]bool{}
	for i, s := range streams {
		n := cfbName16(s.Name)
		if len(n) == 0 || len(n) > 31 {
			return fmt.Errorf("distpkg: a compound file's stream name %q is %d code units (1 to 31)", s.Name, len(n))
		}
		key := string(utf16.Decode(n))
		for j := range n {
			n[j] = cfbUpper(n[j])
		}
		up := string(utf16.Decode(n))
		if seen[up] {
			return fmt.Errorf("distpkg: two streams named %q", key)
		}
		seen[up] = true
		entries[i] = &entry{name: cfbName16(s.Name), data: s.Data, left: cfbNoStream, right: cfbNoStream}
	}
	sort.Slice(entries, func(i, j int) bool { return cfbLess(entries[i].name, entries[j].name) })
	// The root's children as a balanced binary search tree, every node
	// black (a valid red-black tree's colors are a reader's concern only
	// for inserting): entry i is directory entry i+1.
	var build func(lo, hi int) uint32
	build = func(lo, hi int) uint32 {
		if lo >= hi {
			return cfbNoStream
		}
		mid := (lo + hi) / 2
		entries[mid].left = build(lo, mid)
		entries[mid].right = build(mid+1, hi)
		return uint32(mid + 1)
	}
	rootChild := build(0, len(entries))

	// The mini stream: the small streams, each from a mini sector of its
	// own.
	var mini []byte
	var miniFAT []uint32
	for _, e := range entries {
		if len(e.data) == 0 {
			e.start = cfbEndOfChain
			continue
		}
		if len(e.data) >= cfbMiniCutoff {
			continue
		}
		e.start = uint32(len(miniFAT))
		n := (len(e.data) + cfbMiniSector - 1) / cfbMiniSector
		for k := 0; k < n; k++ {
			next := uint32(len(miniFAT) + 1)
			if k == n-1 {
				next = cfbEndOfChain
			}
			miniFAT = append(miniFAT, next)
		}
		mini = append(mini, e.data...)
		mini = append(mini, make([]byte, n*cfbMiniSector-len(e.data))...)
	}
	sectors := func(n int) int { return (n + cfbSector - 1) / cfbSector }
	dirSectors := (len(entries) + 1 + cfbEntries - 1) / cfbEntries
	miniFATSectors := sectors(len(miniFAT) * 4)
	miniSectors := sectors(len(mini))
	data := dirSectors + miniFATSectors + miniSectors
	for _, e := range entries {
		if len(e.data) >= cfbMiniCutoff {
			data += sectors(len(e.data))
		}
	}
	// The FAT covers every sector, its own and the DIFAT's too.
	fatSectors, difSectors := 0, 0
	for {
		total := data + fatSectors + difSectors
		need := (total + cfbFATEntries - 1) / cfbFATEntries
		d := 0
		if need > cfbHeaderFAT {
			d = (need - cfbHeaderFAT + cfbFATEntries - 2) / (cfbFATEntries - 1)
		}
		if need == fatSectors && d == difSectors {
			break
		}
		fatSectors, difSectors = need, d
	}
	total := data + fatSectors + difSectors
	if uint64(total) >= cfbDIFSect {
		return errors.New("distpkg: the compound file is too big")
	}
	fat := make([]uint32, fatSectors*cfbFATEntries)
	for i := range fat {
		fat[i] = cfbFree
	}
	next := 0
	chain := func(n int) uint32 {
		if n == 0 {
			return cfbEndOfChain
		}
		start := next
		for k := 0; k < n; k++ {
			if k == n-1 {
				fat[next] = cfbEndOfChain
			} else {
				fat[next] = uint32(next + 1)
			}
			next++
		}
		return uint32(start)
	}
	fatStart := next
	for k := 0; k < fatSectors; k++ {
		fat[next] = cfbFATSect
		next++
	}
	difStart := next
	for k := 0; k < difSectors; k++ {
		fat[next] = cfbDIFSect
		next++
	}
	dirStart := chain(dirSectors)
	miniFATStart := chain(miniFATSectors)
	miniStart := chain(miniSectors)
	for _, e := range entries {
		if len(e.data) >= cfbMiniCutoff {
			e.start = chain(sectors(len(e.data)))
		}
	}

	le := binary.LittleEndian
	// The header.
	h := make([]byte, cfbSector)
	copy(h, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1})
	le.PutUint16(h[24:], 0x003E)
	le.PutUint16(h[26:], 3)
	le.PutUint16(h[28:], 0xFFFE)
	le.PutUint16(h[30:], 9)
	le.PutUint16(h[32:], 6)
	le.PutUint32(h[44:], uint32(fatSectors))
	le.PutUint32(h[48:], dirStart)
	le.PutUint32(h[56:], cfbMiniCutoff)
	le.PutUint32(h[60:], miniFATStart)
	le.PutUint32(h[64:], uint32(miniFATSectors))
	if difSectors > 0 {
		le.PutUint32(h[68:], uint32(difStart))
	} else {
		le.PutUint32(h[68:], cfbEndOfChain)
	}
	le.PutUint32(h[72:], uint32(difSectors))
	for i := 0; i < cfbHeaderFAT; i++ {
		v := uint32(cfbFree)
		if i < fatSectors {
			v = uint32(fatStart + i)
		}
		le.PutUint32(h[76+4*i:], v)
	}
	if _, err := w.Write(h); err != nil {
		return err
	}
	pad := func(n int) error {
		if r := n % cfbSector; r != 0 {
			_, err := w.Write(make([]byte, cfbSector-r))
			return err
		}
		return nil
	}

	fb := make([]byte, len(fat)*4)
	for i, v := range fat {
		le.PutUint32(fb[4*i:], v)
	}
	if _, err := w.Write(fb); err != nil {
		return err
	}
	// The DIFAT sectors: the FAT sectors past the header's 109, 127 a
	// sector, each ending with the next DIFAT sector.
	for k := 0; k < difSectors; k++ {
		b := make([]byte, cfbSector)
		for i := 0; i < cfbFATEntries-1; i++ {
			v := uint32(cfbFree)
			if n := cfbHeaderFAT + k*(cfbFATEntries-1) + i; n < fatSectors {
				v = uint32(fatStart + n)
			}
			le.PutUint32(b[4*i:], v)
		}
		nextDif := uint32(cfbEndOfChain)
		if k < difSectors-1 {
			nextDif = uint32(difStart + k + 1)
		}
		le.PutUint32(b[cfbSector-4:], nextDif)
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	// The directory: the root, then the streams.
	dir := make([]byte, dirSectors*cfbSector)
	putEntry := func(i int, name []uint16, typ byte, left, right, child uint32, cls []byte, start uint32, size uint64) {
		b := dir[i*128 : (i+1)*128]
		for k, c := range name {
			le.PutUint16(b[2*k:], c)
		}
		le.PutUint16(b[64:], uint16(2*(len(name)+1)))
		b[66] = typ
		b[67] = 1 // black
		le.PutUint32(b[68:], left)
		le.PutUint32(b[72:], right)
		le.PutUint32(b[76:], child)
		copy(b[80:96], cls)
		le.PutUint32(b[116:], start)
		le.PutUint64(b[120:], size)
	}
	rootStart := uint32(cfbEndOfChain)
	if len(mini) > 0 {
		rootStart = miniStart
	}
	putEntry(0, cfbName16("Root Entry"), 5, cfbNoStream, cfbNoStream, rootChild, clsid[:], rootStart, uint64(len(mini)))
	for i, e := range entries {
		putEntry(i+1, e.name, 2, e.left, e.right, cfbNoStream, nil, e.start, uint64(len(e.data)))
	}
	// Unused entries: no name, siblings and child none.
	for i := len(entries) + 1; i < dirSectors*cfbEntries; i++ {
		b := dir[i*128 : (i+1)*128]
		le.PutUint32(b[68:], cfbNoStream)
		le.PutUint32(b[72:], cfbNoStream)
		le.PutUint32(b[76:], cfbNoStream)
	}
	if _, err := w.Write(dir); err != nil {
		return err
	}
	mf := make([]byte, miniFATSectors*cfbSector)
	for i := range mf {
		mf[i] = 0xFF
	}
	for i, v := range miniFAT {
		le.PutUint32(mf[4*i:], v)
	}
	if _, err := w.Write(mf); err != nil {
		return err
	}
	if _, err := w.Write(mini); err != nil {
		return err
	}
	if err := pad(len(mini)); err != nil {
		return err
	}
	for _, e := range entries {
		if len(e.data) < cfbMiniCutoff {
			continue
		}
		if _, err := w.Write(e.data); err != nil {
			return err
		}
		if err := pad(len(e.data)); err != nil {
			return err
		}
	}
	return nil
}

// readCFB reads a compound file's root streams back, by name: what the
// tests check a written one by, and what reads an MSI back (version 3
// and 4).
func readCFB(b []byte) (map[string][]byte, [16]byte, error) {
	var clsid [16]byte
	le := binary.LittleEndian
	if len(b) < 512 || string(b[:8]) != "\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1" {
		return nil, clsid, errors.New("not a compound file")
	}
	ss := 1 << le.Uint16(b[30:])
	ms := 1 << le.Uint16(b[32:])
	cutoff := int(le.Uint32(b[56:]))
	sector := func(i uint32) []byte {
		off := (int(i) + 1) * ss
		if off < 0 || off+ss > len(b) {
			return nil
		}
		return b[off : off+ss]
	}
	// The FAT's sectors: the header's, then the DIFAT's.
	var fatSecs []uint32
	nfat := int(le.Uint32(b[44:]))
	for i := 0; i < cfbHeaderFAT && len(fatSecs) < nfat; i++ {
		fatSecs = append(fatSecs, le.Uint32(b[76+4*i:]))
	}
	for d := le.Uint32(b[68:]); d != cfbEndOfChain && d != cfbFree && len(fatSecs) < nfat; {
		s := sector(d)
		if s == nil {
			return nil, clsid, errors.New("bad DIFAT")
		}
		for i := 0; i < ss/4-1 && len(fatSecs) < nfat; i++ {
			fatSecs = append(fatSecs, le.Uint32(s[4*i:]))
		}
		d = le.Uint32(s[ss-4:])
	}
	var fat []uint32
	for _, f := range fatSecs {
		s := sector(f)
		if s == nil {
			return nil, clsid, errors.New("bad FAT sector")
		}
		for i := 0; i < ss/4; i++ {
			fat = append(fat, le.Uint32(s[4*i:]))
		}
	}
	read := func(start uint32, size int) ([]byte, error) {
		var out []byte
		for s, n := start, 0; s != cfbEndOfChain; n++ {
			if int(s) >= len(fat) || n > len(fat) {
				return nil, errors.New("bad chain")
			}
			sec := sector(s)
			if sec == nil {
				return nil, errors.New("chain past the end")
			}
			out = append(out, sec...)
			s = fat[s]
		}
		if size >= 0 {
			if len(out) < size {
				return nil, errors.New("short stream")
			}
			out = out[:size]
		}
		return out, nil
	}
	dir, err := read(le.Uint32(b[48:]), -1)
	if err != nil {
		return nil, clsid, err
	}
	if len(dir) < 128 {
		return nil, clsid, errors.New("no root entry")
	}
	copy(clsid[:], dir[80:96])
	miniStream, err := read(le.Uint32(dir[116:]), int(le.Uint64(dir[120:])))
	if err != nil {
		return nil, clsid, err
	}
	miniFAT, err := read(le.Uint32(b[60:]), int(le.Uint32(b[64:]))*ss)
	if err != nil && le.Uint32(b[64:]) > 0 {
		return nil, clsid, err
	}
	readMini := func(start uint32, size int) ([]byte, error) {
		var out []byte
		for s, n := start, 0; s != cfbEndOfChain && len(out) < size; n++ {
			if int(s)*4+4 > len(miniFAT) || n > len(miniFAT) {
				return nil, errors.New("bad mini chain")
			}
			off := int(s) * ms
			if off+ms > len(miniStream) {
				return nil, errors.New("mini chain past the end")
			}
			out = append(out, miniStream[off:off+ms]...)
			s = le.Uint32(miniFAT[4*s:])
		}
		if len(out) < size {
			return nil, errors.New("short mini stream")
		}
		return out[:size], nil
	}
	out := map[string][]byte{}
	// The root's children, walked through the tree from its child.
	var walk func(id uint32, depth int) error
	walk = func(id uint32, depth int) error {
		if id == cfbNoStream {
			return nil
		}
		if depth > 64 || int(id+1)*128 > len(dir) {
			return errors.New("bad directory tree")
		}
		e := dir[id*128 : (id+1)*128]
		n := int(le.Uint16(e[64:]))/2 - 1
		if n < 0 || n > 31 {
			return errors.New("bad entry name")
		}
		name := make([]uint16, n)
		for i := range name {
			name[i] = le.Uint16(e[2*i:])
		}
		if e[66] == 2 {
			size := int(le.Uint64(e[120:]))
			var data []byte
			var err error
			switch {
			case size == 0:
			case size < cutoff:
				data, err = readMini(le.Uint32(e[116:]), size)
			default:
				data, err = read(le.Uint32(e[116:]), size)
			}
			if err != nil {
				return fmt.Errorf("%q: %w", string(utf16.Decode(name)), err)
			}
			out[string(utf16.Decode(name))] = data
		}
		if err := walk(le.Uint32(e[68:]), depth+1); err != nil {
			return err
		}
		return walk(le.Uint32(e[72:]), depth+1)
	}
	if err := walk(le.Uint32(dir[76:]), 0); err != nil {
		return nil, clsid, err
	}
	return out, clsid, nil
}
