package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func testLibrary(t *testing.T) *library {
	t.Helper()
	l, err := newLibrary(t.TempDir(), "no-exiftool", func(string, any) {})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestAppSettingsFromBeforeTheyExisted(t *testing.T) {
	l := testLibrary(t)
	if err := os.WriteFile(filepath.Join(l.dataDir, "settings.json"), []byte(`{"title":"Mine"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := newLibrary(l.dataDir, "no-exiftool", nil)
	if err != nil {
		t.Fatal(err)
	}
	if a := l.settings.App; l.settings.Title != "Mine" || a.Theme != "system" || a.Gap != 20 || !a.CaptionTips || a.Folder != "Tagged Photos" {
		t.Errorf("%+v", l.settings)
	}
}

func TestFolderNames(t *testing.T) {
	was := defaultSettings().App
	for _, bad := range []string{"", " ", "a/b", `a\b`, "..", "x.", "CON", "$x"} {
		if a := (AppSettings{Folder: bad}); a.update(was) == nil {
			t.Errorf("%q was allowed", bad)
		}
	}
	a := AppSettings{Folder: " Selects "}
	if err := a.update(was); err != nil || a.Folder != "Selects" || !slices.Equal(a.Past, []string{"Tagged Photos"}) {
		t.Errorf("%+v %v", a, err)
	}
	b := AppSettings{Folder: "Best"}
	if err := b.update(a); err != nil || !slices.Equal(b.Past, []string{"Tagged Photos", "Selects"}) {
		t.Errorf("%+v %v", b, err)
	}
}

func TestRenamedFolderIsNeverReadAsPhotos(t *testing.T) {
	l, dir := testLibrary(t), t.TempDir()
	for _, f := range []string{"a.jpg", "Sub/b.jpg", "To Upload/c.jpg", "Tagged Photos/d.jpg", "Selects/e.jpg", "Best/f.jpg", "Sub/Selects/g.jpg"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), nil, 0o600)
	}
	app := AppSettings{Folder: "Best", Past: []string{"Tagged Photos", "Selects"}}
	photos, _, err := scan(dir, filepath.Join(dir, "Best"), app)
	if err != nil || len(photos) != 2 {
		t.Errorf("found %d photos, want 2 (%v)", len(photos), err)
	}
	// The usual folder follows its name; one the user picked stays.
	empty, picked := t.TempDir(), t.TempDir()
	l.settings.App = app
	for saved, want := range map[string]string{filepath.Join(empty, "Selects"): filepath.Join(empty, "Best"), picked: picked} {
		l.folder, l.output = empty, saved
		if err := l.persistSession(); err != nil {
			t.Fatal(err)
		}
		if err := l.open(empty); err != nil || l.output != want {
			t.Errorf("%s: copies go to %s (%v)", saved, l.output, err)
		}
	}
}

func TestClearForgetsEverythingButPhotos(t *testing.T) {
	l, dir := testLibrary(t), t.TempDir()
	photo := filepath.Join(dir, "a.jpg")
	os.WriteFile(photo, []byte("photo"), 0o600)
	l.settings.Photographers = []Photographer{{Number: 1, Name: "Cadet Test"}}
	l.folder = dir
	writeJSON(filepath.Join(l.dataDir, "settings.json"), l.settings)
	writeJSON(filepath.Join(l.dataDir, "numbers.json"), l.numbers)
	l.persistSession()
	l.busy = true
	if l.clear() == nil {
		t.Error("cleared during a save")
	}
	l.busy = false
	if err := l.clear(); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(l.dataDir); len(left) != 0 || len(l.settings.Photographers) != 0 || l.folder != "" {
		t.Errorf("left %v, %+v", left, l.settings)
	}
	if b, _ := os.ReadFile(photo); string(b) != "photo" {
		t.Error("the photo changed")
	}
}
