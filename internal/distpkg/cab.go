package distpkg

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"
)

// A cabinet (MS-CAB, .cab) is what an MSI's files are in: a header, its
// folders (each a compressed run of data), its files (each a range of a
// folder's uncompressed data), and each folder's data blocks, 32 KB of
// it at most a block. MSZIP compresses each block on its own, "CK" and a
// DEFLATE stream (msi.dll's FDI keeps the window between a folder's
// blocks, which a block that never reaches back doesn't need).

const (
	cabBlock      = 32 << 10
	cabMaxBlocks  = 0xFFFF
	cabNameIsUTF8 = 0x80
	cabArchive    = 0x20
)

// A CabFile is one file of a cabinet: its name in it (an MSI's: the
// File table's key) and its contents.
type CabFile struct {
	Name string
	File File
}

// writeCab writes a cabinet of files, MSZIP-compressed, each with time
// t, to w, and returns its size.
func writeCab(w io.Writer, files []CabFile, t time.Time) (int64, error) {
	if len(files) == 0 || len(files) > 0xFFFF {
		return 0, fmt.Errorf("distpkg: a cabinet holds 1 to 65535 files, not %d", len(files))
	}
	type folder struct {
		blocks [][]byte // CFDATA: the header and the data
	}
	type entry struct {
		name          []byte
		size, offset  uint32
		folder        uint16
		attribs       uint16
		date, timeDOS uint16
	}
	var folders []*folder
	var entries []entry
	cur := &folder{}
	folders = append(folders, cur)
	var pending []byte // a block's uncompressed bytes not written yet
	var offset uint64  // in the folder
	var fw *flate.Writer
	var cbuf bytes.Buffer
	flush := func(final bool) error {
		for len(pending) >= cabBlock || final && len(pending) > 0 {
			n := min(len(pending), cabBlock)
			cbuf.Reset()
			cbuf.WriteString("CK")
			if fw == nil {
				var err error
				if fw, err = flate.NewWriter(&cbuf, flate.BestCompression); err != nil {
					return err
				}
			} else {
				fw.Reset(&cbuf)
			}
			if _, err := fw.Write(pending[:n]); err != nil {
				return err
			}
			if err := fw.Close(); err != nil {
				return err
			}
			c := cbuf.Bytes()
			b := make([]byte, 8+len(c))
			binary.LittleEndian.PutUint16(b[4:], uint16(len(c)))
			binary.LittleEndian.PutUint16(b[6:], uint16(n))
			copy(b[8:], c)
			binary.LittleEndian.PutUint32(b, cabChecksum(b[8:], b[4:8]))
			cur.blocks = append(cur.blocks, b)
			pending = pending[n:]
		}
		return nil
	}
	tm, date := dosDateTime(t)
	buf := make([]byte, 256<<10)
	for _, f := range files {
		size, err := f.File.Size()
		if err != nil {
			return 0, err
		}
		if size > 0x7FFF8000 {
			return 0, fmt.Errorf("distpkg: %s is too big for a cabinet (2 GB at most)", f.Name)
		}
		// A new folder when this file would take this one past its
		// blocks' count or its 2 GB.
		if blocks := (offset + uint64(size) + cabBlock - 1) / cabBlock; offset > 0 && (blocks > cabMaxBlocks || offset+uint64(size) > 0x7FFF8000) {
			if err := flush(true); err != nil {
				return 0, err
			}
			cur = &folder{}
			folders = append(folders, cur)
			offset = 0
		}
		if len(folders) > 0xFFFF {
			return 0, errors.New("distpkg: too much for a cabinet")
		}
		e := entry{name: []byte(f.Name), size: uint32(size), offset: uint32(offset), folder: uint16(len(folders) - 1), attribs: cabArchive, date: date, timeDOS: tm}
		for _, c := range e.name {
			if c >= 0x80 {
				e.attribs |= cabNameIsUTF8
				break
			}
		}
		entries = append(entries, e)
		r, err := f.File.Open()
		if err != nil {
			return 0, err
		}
		for {
			n, err := r.Read(buf)
			pending = append(pending, buf[:n]...)
			if ferr := flush(false); ferr != nil {
				r.Close()
				return 0, ferr
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				r.Close()
				return 0, err
			}
		}
		r.Close()
		offset += uint64(size)
	}
	if err := flush(true); err != nil {
		return 0, err
	}

	// The header (36 bytes), the folders (8 each), the files, the data.
	le := binary.LittleEndian
	filesSize := 0
	for _, e := range entries {
		filesSize += 16 + len(e.name) + 1
	}
	headerSize := 36 + 8*len(folders)
	dataAt := headerSize + filesSize
	total := dataAt
	for _, f := range folders {
		for _, b := range f.blocks {
			total += len(b)
		}
	}
	if uint64(total) > 0xFFFFFFFF {
		return 0, errors.New("distpkg: the cabinet is over 4 GB")
	}
	var h bytes.Buffer
	h.WriteString("MSCF")
	binary.Write(&h, le, uint32(0))
	binary.Write(&h, le, uint32(total))
	binary.Write(&h, le, uint32(0))
	binary.Write(&h, le, uint32(headerSize)) // coffFiles
	binary.Write(&h, le, uint32(0))
	h.Write([]byte{3, 1}) // version 1.3
	binary.Write(&h, le, uint16(len(folders)))
	binary.Write(&h, le, uint16(len(entries)))
	binary.Write(&h, le, uint16(0)) // flags
	binary.Write(&h, le, uint16(0)) // setID
	binary.Write(&h, le, uint16(0)) // iCabinet
	at := dataAt
	for _, f := range folders {
		binary.Write(&h, le, uint32(at))
		binary.Write(&h, le, uint16(len(f.blocks)))
		binary.Write(&h, le, uint16(1)) // MSZIP
		for _, b := range f.blocks {
			at += len(b)
		}
	}
	for _, e := range entries {
		binary.Write(&h, le, e.size)
		binary.Write(&h, le, e.offset)
		binary.Write(&h, le, e.folder)
		binary.Write(&h, le, e.date)
		binary.Write(&h, le, e.timeDOS)
		binary.Write(&h, le, e.attribs)
		h.Write(e.name)
		h.WriteByte(0)
	}
	if _, err := w.Write(h.Bytes()); err != nil {
		return 0, err
	}
	for _, f := range folders {
		for _, b := range f.blocks {
			if _, err := w.Write(b); err != nil {
				return 0, err
			}
		}
	}
	return int64(total), nil
}

// cabChecksum is a data block's checksum (CFDATA's csum): its data's,
// then its cbData and cbUncomp's, four bytes at a time XORed, as
// cabinet.dll computes it.
func cabChecksum(data, sizes []byte) uint32 {
	return cabSum(sizes, cabSum(data, 0))
}

func cabSum(b []byte, seed uint32) uint32 {
	s := seed
	n := len(b) / 4
	for i := 0; i < n; i++ {
		s ^= binary.LittleEndian.Uint32(b[4*i:])
	}
	var ul uint32
	rest := b[4*n:]
	switch len(rest) {
	case 3:
		ul |= uint32(rest[0]) << 16
		rest = rest[1:]
		fallthrough
	case 2:
		ul |= uint32(rest[0]) << 8
		rest = rest[1:]
		fallthrough
	case 1:
		ul |= uint32(rest[0])
	}
	return s ^ ul
}

// readCab reads a cabinet's files back, by name, checking its blocks'
// checksums: the tests'.
func readCab(b []byte) (map[string][]byte, []string, error) {
	le := binary.LittleEndian
	if len(b) < 36 || string(b[:4]) != "MSCF" {
		return nil, nil, errors.New("not a cabinet")
	}
	if int(le.Uint32(b[8:])) != len(b) {
		return nil, nil, fmt.Errorf("cbCabinet %d, the file %d", le.Uint32(b[8:]), len(b))
	}
	nf, nfiles := int(le.Uint16(b[26:])), int(le.Uint16(b[28:]))
	if le.Uint16(b[30:]) != 0 {
		return nil, nil, errors.New("flags set")
	}
	var data [][]byte
	for i := 0; i < nf; i++ {
		f := b[36+8*i:]
		at, n, typ := int(le.Uint32(f)), int(le.Uint16(f[4:])), le.Uint16(f[6:])
		if typ != 1 {
			return nil, nil, fmt.Errorf("folder %d's compression is %d", i, typ)
		}
		var out []byte
		var window []byte
		for k := 0; k < n; k++ {
			if at+8 > len(b) {
				return nil, nil, errors.New("block past the end")
			}
			cb, cu := int(le.Uint16(b[at+4:])), int(le.Uint16(b[at+6:]))
			blk := b[at+8 : at+8+cb]
			if sum := le.Uint32(b[at:]); sum != 0 && sum != cabChecksum(blk, b[at+4:at+8]) {
				return nil, nil, fmt.Errorf("folder %d block %d: bad checksum", i, k)
			}
			if cu > cabBlock || string(blk[:2]) != "CK" {
				return nil, nil, fmt.Errorf("folder %d block %d: not MSZIP", i, k)
			}
			r := flate.NewReaderDict(bytes.NewReader(blk[2:]), window)
			u, err := io.ReadAll(r)
			if err != nil || len(u) != cu {
				return nil, nil, fmt.Errorf("folder %d block %d: %v (%d bytes, want %d)", i, k, err, len(u), cu)
			}
			out = append(out, u...)
			window = u
			at += 8 + cb
		}
		data = append(data, out)
	}
	files := map[string][]byte{}
	var order []string
	p := int(le.Uint32(b[16:]))
	for i := 0; i < nfiles; i++ {
		size, off, folder := int(le.Uint32(b[p:])), int(le.Uint32(b[p+4:])), int(le.Uint16(b[p+8:]))
		end := bytes.IndexByte(b[p+16:], 0)
		name := string(b[p+16 : p+16+end])
		p += 16 + end + 1
		if folder >= len(data) || off+size > len(data[folder]) {
			return nil, nil, fmt.Errorf("%s: past its folder", name)
		}
		files[name] = data[folder][off : off+size]
		order = append(order, name)
	}
	return files, order, nil
}
