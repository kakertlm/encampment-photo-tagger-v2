package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"
)

// Fast path for JPEGs. ExifTool is careful but handles every byte of every
// photo. Most photos in a batch get the same XMP and IPTC, so ExifTool builds
// those blocks once on a tiny stand-in file and they are reused. EXIF differs
// per photo and is edited here by appending: nothing already in the block
// moves, so maker notes and previews stay valid. Anything unusual returns
// errSlowPath and is left to ExifTool.

var errSlowPath = errors.New("needs ExifTool")

const (
	exifHeader  = "Exif\x00\x00"
	xmpHeader   = "http://ns.adobe.com/xap/1.0/\x00"
	xmpExtended = "http://ns.adobe.com/xmp/extension/\x00"
	psHeader    = "Photoshop 3.0\x00"
	maxPayload  = 65533
)

// standIn is a complete 1x1 JPEG after its SOI marker.
var standIn = []byte{
	0xFF, 0xDB, 0, 67, 0,
	1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1,
	1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1,
	0xFF, 0xC0, 0, 11, 8, 0, 1, 0, 1, 1, 1, 0x11, 0,
	0xFF, 0xC4, 0, 20, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0xFF, 0xDA, 0, 8, 1, 1, 0, 0, 0x3F, 0, 0x7F, 0xFF, 0xD9,
}

type segment struct {
	marker byte
	raw    []byte // marker, length and payload
}

func (s segment) payload() []byte { return s.raw[4:] }
func (s segment) is(marker byte, header string) bool {
	return s.marker == marker && bytes.HasPrefix(s.payload(), []byte(header))
}

func newSegment(marker byte, payload []byte) []byte {
	n := len(payload) + 2
	return append([]byte{0xFF, marker, byte(n >> 8), byte(n)}, payload...)
}

// splitJPEG returns the segments before the image data, and the rest.
func splitJPEG(b []byte) (segs []segment, rest []byte, err error) {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return nil, nil, errSlowPath
	}
	for at := 2; ; {
		if at+4 > len(b) || b[at] != 0xFF {
			return nil, nil, errSlowPath
		}
		m := b[at+1]
		if m < 0xC0 || (m >= 0xD0 && m <= 0xD9) || m == 0xFF {
			return nil, nil, errSlowPath
		}
		if m < 0xE0 || m == 0xFE { // past the application segments
			return segs, b[at:], nil
		}
		end := at + 2 + int(binary.BigEndian.Uint16(b[at+2:]))
		if end < at+4 || end > len(b) {
			return nil, nil, errSlowPath
		}
		segs = append(segs, segment{m, b[at:end]})
		at = end
	}
}

type blockCache struct {
	mu   sync.Mutex
	done map[[32]byte]*blockEntry
}

type blockEntry struct {
	once  sync.Once
	extra []byte
	err   error
}

// fastCopy writes dst from src with the given metadata. With repair, damaged
// camera details that no program could read are left out of the copy.
func (l *library) fastCopy(src, dst string, args []string, repair bool) error {
	in, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	segs, rest, err := splitJPEG(in)
	if err != nil {
		return err
	}
	if hasMetadataTrailer(rest) {
		return errSlowPath
	}
	var exifSeg, xmpSeg, psSeg []byte
	var head, tail [][]byte
	sawMPF := false
	for _, s := range segs {
		var slot *[]byte
		switch {
		case s.is(0xE1, exifHeader):
			slot = &exifSeg
		case s.is(0xE1, xmpHeader):
			slot = &xmpSeg
		case s.is(0xED, psHeader):
			slot = &psSeg
		case s.is(0xE1, xmpExtended):
			return errSlowPath
		case s.is(0xE0, "JFIF\x00") && len(tail) == 0:
			head = append(head, s.raw)
			continue
		}
		if slot == nil {
			// Offsets in this block are measured from itself to previews after
			// the photo, so nothing between the two may change size.
			sawMPF = sawMPF || s.is(0xE2, "MPF\x00")
			tail = append(tail, s.raw)
			continue
		}
		if *slot != nil || sawMPF {
			return errSlowPath
		}
		*slot = s.raw
	}
	parts := append([][]byte{in[:2]}, head...)
	blockArgs := args // with no EXIF to preserve, that block can be shared too
	jfif := bytes.Join(head, nil)
	if exifSeg != nil {
		jfif = nil // only a new EXIF block takes its resolution from here
		var exifArgs map[string]string
		exifArgs, blockArgs = splitArgs(args)
		payload, err := editExif(exifSeg[4+len(exifHeader):], exifArgs, repair)
		if err != nil {
			return err
		}
		parts = append(parts, newSegment(0xE1, append([]byte(exifHeader), payload...)))
	}
	extra, err := l.sharedBlocks(jfif, xmpSeg, psSeg, blockArgs)
	if err != nil {
		return err
	}
	parts = append(parts, extra)
	parts = append(append(parts, tail...), rest)
	return replaceFile(dst, src, bytes.Join(parts, nil))
}

func replaceFile(dst, src string, data []byte) error {
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	part := partialName(dst)
	defer os.Remove(part)
	if err := os.WriteFile(part, data, 0o644); err != nil {
		return err
	}
	os.Chtimes(part, st.ModTime(), st.ModTime())
	return os.Rename(part, dst)
}

// hasMetadataTrailer spots the two formats that keep a second copy of the
// caption after the photo, which would otherwise go stale.
func hasMetadataTrailer(b []byte) bool {
	n := len(b)
	return n > 12 && (bytes.HasPrefix(b[n-12:], []byte("AXS")) || bytes.HasSuffix(b, []byte{0xA1, 0xB2, 0xC3, 0xD4}))
}

func splitArgs(args []string) (exif map[string]string, blocks []string) {
	exif = map[string]string{}
	for _, a := range args {
		name, value, _ := strings.Cut(a, "=")
		name = strings.TrimPrefix(strings.TrimPrefix(name, "#[CSTR]"), "-")
		if strings.HasPrefix(name, "IFD0:") || strings.HasPrefix(name, "ExifIFD:") {
			if strings.HasPrefix(a, "#[CSTR]") {
				value = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, `$`, `\@`, `@`, `\n`, "\n").Replace(value)
			}
			exif[name] = value
		} else {
			blocks = append(blocks, a)
		}
	}
	return exif, blocks
}

// sharedBlocks returns the finished XMP, Photoshop/IPTC and any new EXIF segments.
func (l *library) sharedBlocks(jfif, xmpSeg, psSeg []byte, args []string) ([]byte, error) {
	h := sha256.New()
	for _, b := range [][]byte{jfif, xmpSeg, psSeg, []byte(strings.Join(args, "\n"))} {
		sum := sha256.Sum256(b)
		h.Write(sum[:])
	}
	key := [32]byte(h.Sum(nil))
	l.blocks.mu.Lock()
	e := l.blocks.done[key]
	if e == nil {
		e = &blockEntry{}
		l.blocks.done[key] = e
	}
	l.blocks.mu.Unlock()
	e.once.Do(func() { e.extra, e.err = l.buildBlocks(jfif, xmpSeg, psSeg, args) })
	return e.extra, e.err
}

func (l *library) buildBlocks(jfif, xmpSeg, psSeg []byte, args []string) ([]byte, error) {
	dir, err := os.MkdirTemp(l.dataDir, "blocks-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	src, dst := filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg")
	small := bytes.Join([][]byte{{0xFF, 0xD8}, jfif, xmpSeg, psSeg, standIn}, nil)
	if err := os.WriteFile(src, small, 0o600); err != nil {
		return nil, err
	}
	if err := l.tools.copyWith(src, dst, args); err != nil {
		return nil, errSlowPath
	}
	out, err := os.ReadFile(dst)
	if err != nil {
		return nil, err
	}
	segs, _, err := splitJPEG(out)
	if err != nil {
		return nil, err
	}
	var extra []byte
	for _, s := range segs {
		if s.is(0xE0, "JFIF\x00") {
			continue // the photo keeps its own
		}
		if !s.is(0xE1, xmpHeader) && !s.is(0xED, psHeader) && !s.is(0xE1, exifHeader) {
			return nil, errSlowPath
		}
		extra = append(extra, s.raw...)
	}
	return extra, nil
}

type ifdEntry struct {
	tag   uint16
	raw   [12]byte
	fresh []byte // new value, or nil to keep raw
}

const (
	typeByte      = 1
	typeASCII     = 2
	typeShort     = 3
	typeLong      = 4
	typeUndefined = 7
)

const exifPointer = 0x8769

var ifd0Tags = map[string]uint16{
	"IFD0:ImageDescription": 0x010E, "IFD0:Artist": 0x013B, "IFD0:Copyright": 0x8298,
	"IFD0:XPTitle": 0x9C9B, "IFD0:XPComment": 0x9C9C, "IFD0:XPAuthor": 0x9C9D,
	"IFD0:XPKeywords": 0x9C9E, "IFD0:XPSubject": 0x9C9F,
}

type tiff struct {
	b      []byte
	order  binary.ByteOrder
	repair bool
}

var typeSize = [...]int{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8, 4}

func (t *tiff) readIFD(at int) (entries []ifdEntry, next uint32, err error) {
	if at < 8 || at+2 > len(t.b) {
		return nil, 0, errSlowPath
	}
	n := int(t.order.Uint16(t.b[at:]))
	end := at + 2 + n*12
	if n == 0 || n > 500 || end+4 > len(t.b) {
		return nil, 0, errSlowPath
	}
	for i := range n {
		var e ifdEntry
		copy(e.raw[:], t.b[at+2+i*12:])
		e.tag = t.order.Uint16(e.raw[:])
		if i > 0 && e.tag <= entries[i-1].tag {
			return nil, 0, errSlowPath // out of order or repeated: let ExifTool judge
		}
		entries = append(entries, e)
	}
	return entries, t.order.Uint32(t.b[end:]), nil
}

// wipe clears a replaced value, so text the user changed doesn't linger.
func (t *tiff) wipe(e ifdEntry) error {
	typ, count := int(t.order.Uint16(e.raw[2:])), int(t.order.Uint32(e.raw[4:]))
	if typ == 0 || typ >= len(typeSize) || count > len(t.b) {
		if t.repair {
			return nil // it points nowhere, so there is nothing to clear
		}
		return errSlowPath
	}
	size := typeSize[typ] * count
	if size <= 4 {
		return nil
	}
	at := int(t.order.Uint32(e.raw[8:]))
	if at < 8 || at+size > len(t.b) {
		if t.repair {
			return nil
		}
		return errSlowPath
	}
	clear(t.b[at : at+size])
	return nil
}

func (t *tiff) entry(tag uint16, typ uint16, value []byte) ifdEntry {
	e := ifdEntry{tag: tag, fresh: value}
	t.order.PutUint16(e.raw[0:], tag)
	t.order.PutUint16(e.raw[2:], typ)
	t.order.PutUint32(e.raw[4:], uint32(len(value)))
	return e
}

// set replaces, adds or (for a nil value) removes a tag.
func (t *tiff) set(entries []ifdEntry, tag, typ uint16, value []byte) ([]ifdEntry, error) {
	i := sort.Search(len(entries), func(i int) bool { return entries[i].tag >= tag })
	if i < len(entries) && entries[i].tag == tag {
		if err := t.wipe(entries[i]); err != nil {
			return nil, err
		}
		entries = append(entries[:i:i], entries[i+1:]...)
	}
	if value == nil {
		return entries, nil
	}
	return append(entries[:i:i], append([]ifdEntry{t.entry(tag, typ, value)}, entries[i:]...)...), nil
}

// appendIFD writes a directory at the end of the block and returns its offset.
func (t *tiff) appendIFD(entries []ifdEntry, next uint32) uint32 {
	for i := range entries {
		e := &entries[i]
		switch {
		case e.fresh == nil:
		case len(e.fresh) <= 4:
			clear(e.raw[8:])
			copy(e.raw[8:], e.fresh)
		default:
			t.align()
			t.order.PutUint32(e.raw[8:], uint32(len(t.b)))
			t.b = append(t.b, e.fresh...)
		}
	}
	t.align()
	at := uint32(len(t.b))
	t.b = t.order.(binary.AppendByteOrder).AppendUint16(t.b, uint16(len(entries)))
	for _, e := range entries {
		t.b = append(t.b, e.raw[:]...)
	}
	t.b = t.order.(binary.AppendByteOrder).AppendUint32(t.b, next)
	return at
}

func (t *tiff) align() {
	if len(t.b)%2 == 1 {
		t.b = append(t.b, 0)
	}
}

func editExif(block []byte, values map[string]string, repair bool) ([]byte, error) {
	if len(block) < 8 {
		return nil, errSlowPath
	}
	t := &tiff{b: bytes.Clone(block), repair: repair}
	switch string(block[:4]) {
	case "II*\x00":
		t.order = binary.LittleEndian
	case "MM\x00*":
		t.order = binary.BigEndian
	default:
		return nil, errSlowPath
	}
	ifd0, next, err := t.readIFD(int(t.order.Uint32(t.b[4:])))
	if err != nil {
		if !repair {
			return nil, err
		}
		t.b, ifd0, next = t.b[:8:8], nil, 0
	}
	var sub []ifdEntry
	var subNext uint32
	if at := slices.IndexFunc(ifd0, func(e ifdEntry) bool { return e.tag == exifPointer }); repair && at >= 0 {
		if _, _, err := t.readIFD(int(t.order.Uint32(ifd0[at].raw[8:]))); err != nil {
			ifd0 = slices.Delete(ifd0, at, at+1)
		}
	}
	if at := slices.IndexFunc(ifd0, func(e ifdEntry) bool { return e.tag == exifPointer }); at >= 0 {
		if sub, subNext, err = t.readIFD(int(t.order.Uint32(ifd0[at].raw[8:]))); err != nil {
			return nil, err
		}
	} else {
		// Files last saved by an editor often lack this directory. These are
		// the entries the EXIF standard requires in it.
		colorSpace := t.order.(binary.AppendByteOrder).AppendUint16(nil, 0xFFFF)
		sub = []ifdEntry{
			t.entry(0x9000, typeUndefined, []byte("0232")), t.entry(0x9101, typeUndefined, []byte{1, 2, 3, 0}),
			t.entry(0xA000, typeUndefined, []byte("0100")), t.entry(0xA001, typeShort, colorSpace),
		}
		t.order.PutUint32(sub[3].raw[4:], 1)
		if ifd0, err = t.set(ifd0, exifPointer, typeLong, []byte{0, 0, 0, 0}); err != nil {
			return nil, err
		}
		for i := range ifd0 {
			if ifd0[i].tag == exifPointer {
				t.order.PutUint32(ifd0[i].raw[4:], 1)
			}
		}
	}
	for name, v := range values {
		if name == "ExifIFD:UserComment" {
			if sub, err = t.set(sub, 0x9286, typeUndefined, t.userComment(v)); err != nil {
				return nil, err
			}
			continue
		}
		if name == "ExifIFD:DateTimeOriginal" {
			if sub, err = t.set(sub, 0x9003, typeASCII, append([]byte(v), 0)); err != nil {
				return nil, err
			}
			continue
		}
		tag, ok := ifd0Tags[name]
		if !ok {
			return nil, errSlowPath
		}
		typ, data := uint16(typeASCII), append([]byte(v), 0)
		if tag >= 0x9C9B {
			typ, data = typeByte, append(utf16Bytes(v, binary.LittleEndian), 0, 0)
		}
		if v == "" {
			data = nil
		}
		if ifd0, err = t.set(ifd0, tag, typ, data); err != nil {
			return nil, err
		}
	}
	subAt := t.appendIFD(sub, subNext)
	for i := range ifd0 {
		if ifd0[i].tag == exifPointer {
			ifd0[i].fresh = nil
			t.order.PutUint32(ifd0[i].raw[8:], subAt)
		}
	}
	root := t.appendIFD(ifd0, next)
	t.order.PutUint32(t.b[4:], root)
	if len(t.b)+len(exifHeader) > maxPayload {
		return nil, errSlowPath
	}
	return t.b, nil
}

func (t *tiff) userComment(v string) []byte {
	if v == "" {
		return nil
	}
	for _, r := range v {
		if r > 126 {
			return append([]byte("UNICODE\x00"), utf16Bytes(v, t.order)...)
		}
	}
	return append([]byte("ASCII\x00\x00\x00"), v...)
}

func utf16Bytes(s string, order binary.ByteOrder) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s)) {
		out = order.(binary.AppendByteOrder).AppendUint16(out, u)
	}
	return out
}
