package main

import (
	"encoding/json"
	"testing"
)

func TestCameraNumber(t *testing.T) {
	for name, want := range map[string]int{
		"IMG_1234.JPG": 1234, "DSC01234.JPG": 1234, "_DSC0042.jpg": 42, "P1010123.JPG": 123,
		"0T1A9876.JPG": 9876, "IMG_1234 (2).jpg": 1234, "IMG_1234-Edit.jpg": 1234, "IMG_E1234.HEIC": 1234,
		"20261227_150500.jpg": 0, "PXL_20261227_150500123.jpg": 0, "scan.tif": 0, "IMG_0000.JPG": 0,
	} {
		if got, _ := cameraNumber(name); got != want {
			t.Errorf("%s: got %d, want %d", name, got, want)
		}
	}
}

func TestDayFollowsPhotoThenFolderThenDate(t *testing.T) {
	s := defaultSettings()
	s.Arrival = "2026-12-26"
	for date, want := range map[string]DayCode{"2026-12-23": "SD1", "2026-12-25": "SD3", "2026-12-26": "D0", "2026-12-28": "D2", "2026-12-22": "", "2027-01-20": ""} {
		p := &Photo{Taken: date + "T00:10:00"}
		if d, ok := p.day(&s); d != want || ok != (want != "") {
			t.Errorf("%s: got %q %v, want %q", date, d, ok, want)
		}
	}
	p := &Photo{Taken: "2026-12-28T10:00:00"}
	s.Day = "SD2"
	if d, _ := p.day(&s); d != "SD2" {
		t.Errorf("folder day: %s", d)
	}
	p.Edit.Day = "D6"
	if d, _ := p.day(&s); d != "D6" {
		t.Errorf("photo day: %s", d)
	}
	p.Edit.Day = "GONE"
	if _, ok := p.day(&s); ok {
		t.Error("a removed day should need choosing again")
	}
}

func TestRoughDateNeverBeatsCamera(t *testing.T) {
	s := defaultSettings()
	s.Arrival = "2026-12-26"
	p := &Photo{Edit: Edit{Taken: "2026-12-28T14:00"}}
	if d, _ := p.day(&s); d != "D2" {
		t.Errorf("rough date gave %q", d)
	}
	p.Taken = "2026-12-27T09:00:00"
	if d, _ := p.day(&s); d != "D1" {
		t.Errorf("camera date gave %q", d)
	}
}

func TestOneCodeCanCoverSeveralDates(t *testing.T) {
	s := defaultSettings()
	s.Arrival = "2026-12-26"
	for i := range 3 {
		s.Days[i].Code = "RST"
	}
	if err := checkDays(s.Days); err != nil {
		t.Fatal(err)
	}
	for _, date := range []string{"2026-12-23", "2026-12-25"} {
		p := &Photo{Taken: date + "T09:00:00"}
		if d, _ := p.day(&s); d != "RST" {
			t.Errorf("%s: %q", date, d)
		}
	}
}

func TestStaffCodesFromVersion11(t *testing.T) {
	s := Settings{Days: []Day{{"S1", "Staff Day 1"}, {"S2", "Setup"}, {"D0", "Arrival Day"}}}
	s.migrate()
	if s.Days[0].Code != "SD1" || s.Days[1].Code != "S2" {
		t.Errorf("%+v", s.Days)
	}
	if s.currentCode("S1") != "SD1" || s.currentCode("S2") != "S2" || s.currentCode("D0") != "D0" {
		t.Error("saved codes not carried over")
	}
}

func TestVersion1FilesStillLoad(t *testing.T) {
	s := defaultSettings()
	if err := json.Unmarshal([]byte(`{"startDate":"2026-12-27","day":0}`), &s); err != nil {
		t.Fatal(err)
	}
	s.migrate()
	if s.Arrival != "2026-12-26" || s.Day != "" || len(s.Days) == 0 {
		t.Errorf("settings: %+v", s)
	}
	var sess session
	if err := json.Unmarshal([]byte(`{"day":2,"photos":{"a.jpg":{"edit":{"day":3}}}}`), &sess); err != nil {
		t.Fatal(err)
	}
	if sess.Day != "D2" || sess.Photos["a.jpg"].Edit.Day != "D3" {
		t.Errorf("session: %+v", sess)
	}
}

func TestFinalTagsKeepFileKeywordsUnlessRemoved(t *testing.T) {
	s := Settings{BaseTags: []string{"Cadet"}}
	p := &Photo{Keywords: []string{"cadet", "sunset", "blurry"}, Edit: Edit{Tags: []string{"drill training"}, Removed: []string{"Blurry"}}}
	got := p.finalTags(&s)
	want := []string{"Cadet", "drill training", "sunset"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v", got)
		}
	}
}

func TestOnlyTaggedPhotosAreWanted(t *testing.T) {
	s := Settings{BaseTags: []string{"Cadet"}, Activities: []string{"graduation"}, Units: []string{"Alpha Flight"}}
	for name, c := range map[string]struct {
		photo Photo
		want  bool
	}{
		"untagged":         {Photo{}, false},
		"camera keyword":   {Photo{Keywords: []string{"sunset"}}, false},
		"base tag only":    {Photo{Edit: Edit{Tags: []string{"cadet"}}}, false},
		"activity":         {Photo{Edit: Edit{Tags: []string{"graduation"}}}, true},
		"typed tag":        {Photo{Edit: Edit{Tags: []string{"flag"}}}, true},
		"flight in file":   {Photo{Keywords: []string{"alpha flight"}}, true},
		"removed activity": {Photo{Keywords: []string{"graduation"}, Edit: Edit{Removed: []string{"Graduation"}}}, false},
		"skipped":          {Photo{Edit: Edit{Tags: []string{"graduation"}, Skip: true}}, false},
	} {
		if got := c.photo.wanted(&s); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
