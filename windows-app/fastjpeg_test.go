package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestFastCopyMatchesExifTool saves real camera files both ways and compares
// everything ExifTool can read back. Set EXIFTOOL and SAMPLES (a folder of
// JPEGs, such as t/images in ExifTool's source) to run it.
func TestFastCopyMatchesExifTool(t *testing.T) {
	exe, samples := os.Getenv("EXIFTOOL"), os.Getenv("SAMPLES")
	if exe == "" || samples == "" {
		t.Skip("EXIFTOOL and SAMPLES are not set")
	}
	files, _ := filepath.Glob(filepath.Join(samples, "*.[jJ][pP][gG]"))
	l := &library{dataDir: t.TempDir(), tools: newToolPool(exe), blocks: blockCache{done: map[[32]byte]*blockEntry{}}}
	defer l.tools.close()
	s := defaultSettings()
	s.Current = 1
	caption := "Cadets “march”\nline two \\ $5 @home"
	read := func(path string) string {
		out, _ := exec.Command(exe, "-a", "-G1", "-s", "-n", "-ee", "--System:all", "--File:all", "--ExifTool:ExifToolVersion",
			"--PreviewImageStart", "--MPImageStart", "--ThumbnailOffset", "--IPTCDigest", "--CurrentIPTCDigest", "--XMPToolkit", path).Output()
		if len(out) < 500 && !strings.HasPrefix(path, samples) {
			t.Fatalf("ExifTool read almost nothing from %s", path)
		}
		img, _ := exec.Command(exe, "-b", "-ThumbnailImage", "-PreviewImage", path).Output()
		return fmt.Sprintf("%sembedded previews %x", out, sha256.Sum256(img))
	}
	fast := 0
	for _, f := range files {
		p := &Photo{path: f, Keywords: []string{"kept"}, Edit: Edit{Tags: []string{"drill training"}, Caption: &caption}}
		if strings.HasPrefix(filepath.Base(f), "C") {
			empty := ""
			p.Edit.Caption = &empty
		}
		if len(filepath.Base(f))%2 == 0 {
			p.Edit.Taken = "2026-12-27T14:30"
		}
		args := p.metaArgs(&s)
		dir := t.TempDir()
		a, b := filepath.Join(dir, "fast.jpg"), filepath.Join(dir, "slow.jpg")
		err := l.fastCopy(f, a, args, false)
		if errors.Is(err, errSlowPath) {
			t.Logf("%s: left to ExifTool", filepath.Base(f))
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if err := l.tools.copyWith(f, b, args); err != nil {
			t.Errorf("%s: ExifTool failed where the fast path didn't: %v", f, err)
			continue
		}
		fast++
		x, y := strings.Split(read(a), "\n"), strings.Split(read(b), "\n")
		diff(t, filepath.Base(f), x, y, read(f))
	}
	t.Logf("%d of %d took the fast path", fast, len(files))
}

// diff reports lines that differ, except where the fast copy simply kept what
// the original said (ExifTool tidies a few maker-note details as it goes).
func diff(t *testing.T, name string, fast, slow []string, original string) {
	t.Helper()
	field := func(line string) string { f, _, _ := strings.Cut(line, ":"); return f }
	count, kept := map[string]int{}, map[string]bool{}
	for _, l := range fast {
		count[l]++
	}
	for _, l := range slow {
		count[l]--
	}
	for l, n := range count {
		if n > 0 && strings.Contains(original, l) {
			t.Logf("%s: kept as in the original: %.120s", name, l)
			kept[field(l)] = true
			delete(count, l)
		}
	}
	for l, n := range count {
		if n != 0 && !kept[field(l)] {
			t.Errorf("%s: %+d %.160s", name, n, l)
		}
	}
}
