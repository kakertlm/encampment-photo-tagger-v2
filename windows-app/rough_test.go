package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// exifBlock builds a little-endian EXIF block with a camera name and an
// ExifIFD holding the given entries. A nonzero pointer replaces the real one.
func exifBlock(sub [][4]uint32, pointer uint32) []byte {
	le := binary.LittleEndian
	b := append([]byte(exifHeader+"II*\x00"), 8, 0, 0, 0)
	row := func(tag, typ, count, value uint32) {
		b = le.AppendUint16(b, uint16(tag))
		b = le.AppendUint16(b, uint16(typ))
		b = le.AppendUint32(b, count)
		b = le.AppendUint32(b, value)
	}
	if pointer == 0 {
		pointer = 38
	}
	b = le.AppendUint16(b, 2)
	row(0x010F, typeASCII, 4, 0x004E4143) // Make is "CAN"
	row(exifPointer, typeLong, 1, pointer)
	b = le.AppendUint32(b, 0)
	b = le.AppendUint16(b, uint16(len(sub)))
	for _, e := range sub {
		row(e[0], e[1], e[2], e[3])
	}
	b = le.AppendUint32(b, 0)
	return append(b, "0000:00:00 00:00:00\x00"...)
}

// TestRoughDateIsSaved gives a date to photos that have none, including ones
// whose camera details are damaged, and reads it back from the copies.
func TestRoughDateIsSaved(t *testing.T) {
	dir := t.TempDir()
	exe, err := locateExiftool(dir)
	if err != nil {
		t.Skip("no ExifTool: set EXIFTOOL to run this")
	}
	l := &library{dataDir: dir, exiftool: exe, tools: newToolPool(exe), blocks: blockCache{done: map[[32]byte]*blockEntry{}}}
	defer l.tools.close()
	s := defaultSettings()
	s.Photographers, s.Current = []Photographer{{Number: 1, Name: "Cadet Test"}}, 1
	version := [4]uint32{0x9000, typeUndefined, 4, 0x32333230}
	for name, exif := range map[string][]byte{
		"no-exif":         nil,
		"no-date":         exifBlock([][4]uint32{version}, 0),
		"zero-date":       exifBlock([][4]uint32{version, {0x9003, typeASCII, 20, 56}}, 0),
		"damaged-date":    exifBlock([][4]uint32{version, {0x9003, typeASCII, 20, 0xFFFFF0}}, 0),
		"damaged-notes":   exifBlock([][4]uint32{version, {0x927C, typeUndefined, 500, 0xFFFF00}}, 0),
		"damaged-pointer": exifBlock(nil, 0xFFFF00),
		"damaged-root":    []byte(exifHeader + "II*\x00\x00\x00\x00\x00"),
	} {
		src, dst := filepath.Join(dir, name+".jpg"), filepath.Join(dir, name+"-copy.jpg")
		photo := []byte{0xFF, 0xD8}
		if exif != nil {
			photo = append(photo, newSegment(0xE1, exif)...)
		}
		photo = append(photo, standIn...)
		if err := os.WriteFile(src, photo, 0o600); err != nil {
			t.Fatal(err)
		}
		p := Photo{path: src, Edit: Edit{Tags: []string{"graduation"}, Taken: "2026-12-27T14:30"}}
		if err := l.writeCopy(saveJob{photo: p, args: p.metaArgs(&s)}, dst); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		key := filepath.ToSlash(dst)
		meta, err := readMeta(exe, []string{key})
		if err != nil {
			t.Fatal(err)
		}
		var saved Photo
		saved.load(meta[key])
		if saved.Taken != "2026-12-27T14:30:00" || !strings.Contains(strings.Join(saved.Keywords, ";"), "graduation") {
			t.Errorf("%s: copy has date %q and tags %v", name, saved.Taken, saved.Keywords)
		}
		if after, _ := os.ReadFile(src); !bytes.Equal(after, photo) {
			t.Errorf("%s: the original changed", name)
		}
	}
}

func TestBlankDateFallsBackToTheOther(t *testing.T) {
	var p Photo
	p.load(rawMeta{"ExifIFD:DateTimeOriginal": "0000:00:00 00:00:00", "ExifIFD:CreateDate": "2026:12:27 09:00:00"})
	if p.Taken != "2026-12-27T09:00:00" {
		t.Errorf("got %q", p.Taken)
	}
}
