package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Photographer struct {
	Name   string `json:"name"`
	Number int    `json:"number"`
}

// Day is one day of the event. Code goes into file names.
type Day struct {
	Code DayCode `json:"code"`
	Name string  `json:"name"`
}

type DayCode string

// arrivalCode is the day the Arrival date belongs to.
const arrivalCode DayCode = "D0"

// UnmarshalJSON also accepts version 1.0's plain day numbers.
func (c *DayCode) UnmarshalJSON(b []byte) error {
	var n int
	if json.Unmarshal(b, &n) == nil {
		*c = ""
		if n > 0 {
			*c = DayCode(fmt.Sprintf("D%d", n))
		}
		return nil
	}
	return json.Unmarshal(b, (*string)(c))
}

// Settings describe one encampment and are remembered between runs.
type Settings struct {
	Title         string         `json:"title"`
	Year          string         `json:"year"`
	Code          string         `json:"code"`
	Arrival       string         `json:"arrival"`             // YYYY-MM-DD, the date of day D0
	Days          []Day          `json:"days"`                // consecutive dates, in order
	StartDate     string         `json:"startDate,omitempty"` // version 1.0's date of day 1
	Comments      string         `json:"comments"`            // where the encampment is held
	Copyright     string         `json:"copyright"`
	BaseTags      []string       `json:"baseTags"`
	Activities    []string       `json:"activities"`
	Units         []string       `json:"units"`
	Photographers []Photographer `json:"photographers"`
	Current       int            `json:"current"` // number of the photographer whose photos are being tagged
	Rename        bool           `json:"rename"`
	StripGPS      bool           `json:"stripGPS"`
	Columns       int            `json:"columns"` // previews across
	App           AppSettings    `json:"app"`
	// Day applies to the open folder and is stored with it. "" works the day out
	// from each photo's capture date.
	Day DayCode `json:"day"`
}

// AppSettings are how the app behaves on this computer, whatever the event.
type AppSettings struct {
	Theme       string `json:"theme"`       // system, light or dark
	Advance     bool   `json:"advance"`     // go to the next photo after tagging one
	Gap         int    `json:"gap"`         // quiet minutes before a new group starts
	CaptionTips bool   `json:"captionTips"` // show the caption reminders
	Folder      string `json:"folder"`      // name of the folder copies go in
	// Past holds earlier names of that folder, so copies in them are never
	// taken for new photos.
	Past []string `json:"past"`
}

// isOutput reports whether a folder name is one copies are, or were, saved in.
func (a AppSettings) isOutput(name string) bool {
	return slices.ContainsFunc(append([]string{outputFolderName, oldOutputFolderName, a.Folder}, a.Past...), func(s string) bool { return strings.EqualFold(s, name) })
}

var badFolderName = regexp.MustCompile(`(?i)[\\/:*?"<>|\x00-\x1f]|^\.|\.$|^\$|^(con|prn|aux|nul|com\d|lpt\d)$`)

// update checks new settings against the ones they replace.
func (a *AppSettings) update(was AppSettings) error {
	a.Folder = strings.TrimSpace(a.Folder)
	if a.Folder == "" || badFolderName.MatchString(a.Folder) {
		return errors.New(`the folder for saved copies needs a name that works on every computer, without \ / : * ? " < > | or a dot at either end`)
	}
	a.Past = []string{}
	for _, name := range append(slices.Clone(was.Past), was.Folder) {
		same := func(s string) bool { return strings.EqualFold(s, name) }
		if !same(a.Folder) && !slices.ContainsFunc(a.Past, same) {
			a.Past = append(a.Past, name)
		}
	}
	return nil
}

//go:embed preset.json
var presetJSON []byte

func defaultSettings() Settings {
	s := Settings{App: AppSettings{Theme: "system", Gap: 20, CaptionTips: true, Folder: outputFolderName, Past: []string{}}}
	if err := json.Unmarshal(presetJSON, &s); err != nil {
		panic("preset.json: " + err.Error())
	}
	return s
}

// migrate carries over a day 1 date entered in version 1.0.
func (s *Settings) migrate() {
	if t, err := time.Parse(time.DateOnly, s.StartDate); err == nil && s.Arrival == "" {
		s.Arrival = t.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	s.StartDate = ""
	// Version 1.1 guessed S1 to S3 for staff days. Lists already edited stay as they are.
	for i, d := range s.Days {
		if n, ok := strings.CutPrefix(string(d.Code), "S"); ok && d.Name == "Staff Day "+n && s.dayIndex(DayCode("SD"+n)) < 0 {
			s.Days[i].Code = DayCode("SD" + n)
		}
	}
}

// currentCode turns a staff-day code saved by version 1.1 into today's.
func (s *Settings) currentCode(c DayCode) DayCode {
	if n, ok := strings.CutPrefix(string(c), "S"); ok && s.dayIndex(c) < 0 && s.dayIndex(DayCode("SD"+n)) >= 0 {
		return DayCode("SD" + n)
	}
	return c
}

func (s *Settings) dayIndex(c DayCode) int {
	return slices.IndexFunc(s.Days, func(d Day) bool { return d.Code == c })
}

func (s *Settings) photographer(number int) (Photographer, bool) {
	for _, p := range s.Photographers {
		if p.Number == number {
			return p, true
		}
	}
	return Photographer{}, false
}

// Edit is what the user has decided about one photo.
type Edit struct {
	Tags         []string `json:"tags,omitempty"`
	Removed      []string `json:"removed,omitempty"` // keywords already in the file that should go
	Caption      *string  `json:"caption,omitempty"` // nil keeps the caption already in the file
	Photographer int      `json:"photographer,omitempty"`
	Day          DayCode  `json:"day,omitempty"` // "" follows the folder
	Skip         bool     `json:"skip,omitempty"`
	Taken        string   `json:"taken,omitempty"` // rough YYYY-MM-DDTHH:MM, only for photos with no camera date
}

type Photo struct {
	ID       int      `json:"id"`
	Rel      string   `json:"rel"`
	Taken    string   `json:"taken"` // YYYY-MM-DDTHH:MM:SS, camera local time
	Caption  string   `json:"caption"`
	Keywords []string `json:"keywords"`
	Edit     Edit     `json:"edit"`
	Output   string   `json:"output"` // file name in the output folder once saved
	Saved    bool     `json:"saved"`  // output matches the current edits and settings

	path        string
	subsec      string
	modTime     int64
	size        int64
	orientation int
	fingerprint string // of the last successful save
}

func (p *Photo) ext() string { return strings.ToLower(filepath.Ext(p.path)) }

var junkCaption = regexp.MustCompile(`(?i)^(olympus digital camera|sony dsc|samsung( camera pictures)?|digital camera|minolta digital camera|kodak digital still camera|default|dcim\\.*|\x00*)$`)

func (p *Photo) load(m rawMeta) {
	p.Caption = m.str("XMP-dc:Description", "IPTC:Caption-Abstract", "IFD0:ImageDescription")
	if junkCaption.MatchString(p.Caption) {
		p.Caption = ""
	}
	kw := m.list("XMP-dc:Subject", "IPTC:Keywords")
	kw = append(kw, strings.Split(m.str("IFD0:XPKeywords"), ";")...)
	p.Keywords = mergeTags(kw)
	p.subsec = m.str("ExifIFD:SubSecTimeOriginal")
	p.orientation, _ = strconv.Atoi(m.str("IFD0:Orientation"))
	for _, key := range []string{"ExifIFD:DateTimeOriginal", "ExifIFD:CreateDate"} { // either can be there but blank
		if t, ok := parseExifTime(m.str(key)); ok {
			p.Taken = t.Format("2006-01-02T15:04:05")
			break
		}
	}
}

func parseExifTime(s string) (time.Time, bool) {
	if len(s) < 19 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006:01:02 15:04:05", s[:19])
	return t, err == nil && t.Year() > 1990
}

// mergeTags joins lists, dropping blanks and case-insensitive repeats.
func mergeTags(lists ...[]string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, l := range lists {
		for _, t := range l {
			t = strings.Join(strings.Fields(strings.ReplaceAll(t, ";", " ")), " ")
			if k := strings.ToLower(t); t != "" && !seen[k] {
				seen[k] = true
				out = append(out, t)
			}
		}
	}
	return out
}

func without(list, drop []string) []string {
	gone := map[string]bool{}
	for _, d := range drop {
		gone[strings.ToLower(d)] = true
	}
	var out []string
	for _, t := range list {
		if !gone[strings.ToLower(t)] {
			out = append(out, t)
		}
	}
	return out
}

func (p *Photo) finalTags(s *Settings) []string {
	return mergeTags(s.BaseTags, p.Edit.Tags, without(p.Keywords, p.Edit.Removed))
}

// wanted reports whether a photo should be saved: it isn't skipped, and has an
// activity, a flight or group, or a tag typed in the app. Other keywords that
// were already in the file don't count.
func (p *Photo) wanted(s *Settings) bool {
	if p.Edit.Skip {
		return false
	}
	has := func(list []string, tag string) bool {
		return slices.ContainsFunc(list, func(t string) bool { return strings.EqualFold(t, tag) })
	}
	for _, t := range mergeTags(p.Edit.Tags, without(p.Keywords, p.Edit.Removed)) {
		if !has(s.BaseTags, t) && (has(p.Edit.Tags, t) || has(s.Activities, t) || has(s.Units, t)) {
			return true
		}
	}
	return false
}

// upToDate reports whether the saved copy matches the current edits and settings.
func (p *Photo) upToDate(s *Settings) bool {
	return p.wanted(s) && p.Output != "" && p.fingerprint == p.fingerprintFor(s)
}

func (p *Photo) finalCaption() string {
	if p.Edit.Caption != nil {
		return strings.TrimSpace(*p.Edit.Caption)
	}
	return p.Caption
}

func (p *Photo) finalPhotographer(s *Settings) (Photographer, bool) {
	if p.Edit.Photographer != 0 {
		return s.photographer(p.Edit.Photographer)
	}
	return s.photographer(s.Current)
}

// when is the camera's date, or failing that the user's rough one.
func (p *Photo) when() string {
	if p.Taken != "" {
		return p.Taken
	}
	return p.Edit.Taken
}

// day is the code of the encampment day, or false when it can't be worked out.
func (p *Photo) day(s *Settings) (DayCode, bool) {
	for _, c := range []DayCode{p.Edit.Day, s.Day} {
		if c != "" {
			return c, s.dayIndex(c) >= 0
		}
	}
	arrival, err := time.Parse(time.DateOnly, s.Arrival)
	if err != nil || len(p.when()) < 10 {
		return "", false
	}
	taken, err := time.Parse(time.DateOnly, p.when()[:10])
	if err != nil {
		return "", false
	}
	i := s.dayIndex(arrivalCode) + int(taken.Sub(arrival).Hours()/24)
	if i < 0 || i >= len(s.Days) {
		return "", false
	}
	return s.Days[i].Code, true
}

// namePrefix follows the encampment naming rule, e.g. 2026-TXWE-D1-P1-####.
func (p *Photo) namePrefix(s *Settings) (string, bool) {
	d, ok := p.day(s)
	who, ok2 := p.finalPhotographer(s)
	if !ok || !ok2 {
		return "", false
	}
	return fmt.Sprintf("%s-%s-%s-P%d-", s.Year, s.Code, d, who.Number), true
}

var (
	copySuffix = regexp.MustCompile(`(?i)([ _-]*(\(\d+\)|copy|edit(ed)?))+$`)
	lastDigits = regexp.MustCompile(`(\d+)\D*$`)
)

// cameraNumber is the last four digits of the number the camera gave the file
// (IMG_1234, DSC01234, P1010123). Phone names built from a date and time have
// no such number.
func cameraNumber(name string) (int, bool) {
	stem := copySuffix.ReplaceAllString(strings.TrimSuffix(name, filepath.Ext(name)), "")
	m := lastDigits.FindStringSubmatch(stem)
	if m == nil {
		return 0, false
	}
	switch len(m[1]) {
	case 4, 5, 7:
		n, _ := strconv.Atoi(m[1][len(m[1])-4:])
		return n, n > 0
	}
	return 0, false
}

// identity recognises the same shot again even if its folder has moved.
func (p *Photo) identity() string {
	return fmt.Sprintf("%s|%s|%d", strings.ToLower(filepath.Base(p.path)), p.Taken, p.size)
}

// problem says why a photo can't be saved yet, or "".
func (p *Photo) problem(s *Settings) string {
	if _, ok := p.finalPhotographer(s); !ok {
		return "no photographer chosen"
	}
	if _, ok := p.day(s); s.Rename && !ok {
		return "no event day. Choose the day, or give it a date during the event"
	}
	return ""
}

const stripGPSArg = "-GPS:all="

// metaArgs lists every ExifTool assignment for a photo. Each value goes to all
// the places that matter: IPTC and XMP for SmugMug (IPTC Headline becomes its
// title, Caption-Abstract its caption) and the XP fields for the Details tab in
// Windows Explorer, where the cheat sheet has photographers enter them.
func (p *Photo) metaArgs(s *Settings) []string {
	who, _ := p.finalPhotographer(s)
	caption := p.finalCaption()
	tags := p.finalTags(s)
	args := []string{
		arg("XMP-dc:Title", s.Title), arg("XMP-photoshop:Headline", s.Title),
		arg("IFD0:XPTitle", s.Title), arg("IFD0:XPSubject", s.Title),
		arg("XMP-dc:Description", caption), arg("IFD0:ImageDescription", caption),
		arg("XMP-dc:Creator", who.Name), arg("IFD0:Artist", who.Name), arg("IFD0:XPAuthor", who.Name),
		arg("XMP-dc:Rights", s.Copyright), arg("IFD0:Copyright", s.Copyright),
		arg("XMP-iptcCore:Location", s.Comments), arg("IFD0:XPComment", s.Comments),
		arg("ExifIFD:UserComment", s.Comments),
		arg("IFD0:XPKeywords", strings.Join(tags, ";")),
	}
	args = append(args, "-XMP-dc:Subject=")
	for _, t := range tags {
		args = append(args, arg("XMP-dc:Subject", t))
	}
	switch p.ext() {
	case ".jpg", ".jpeg", ".tif", ".tiff":
		sub := s.Comments
		if len(sub) > 32 { // IPTC limit; the full text is in XMP
			sub = ""
		}
		args = append(args,
			"-IPTC:CodedCharacterSet=UTF8",
			arg("IPTC:ObjectName", s.Title), arg("IPTC:Headline", s.Title),
			arg("IPTC:Caption-Abstract", caption), arg("IPTC:By-line", who.Name),
			arg("IPTC:CopyrightNotice", s.Copyright), arg("IPTC:Sub-location", sub),
			"-IPTC:Keywords=",
		)
		for _, t := range tags {
			args = append(args, arg("IPTC:Keywords", t))
		}
		args = append(args, "-Photoshop:IPTCDigest=new")
	}
	if p.Taken == "" && p.Edit.Taken != "" {
		if t, err := time.Parse("2006-01-02T15:04", p.Edit.Taken); err == nil {
			args = append(args, arg("ExifIFD:DateTimeOriginal", t.Format("2006:01:02 15:04:05")))
		}
	}
	if s.StripGPS {
		args = append(args, stripGPSArg, "-XMP-exif:GPS*=")
	}
	return args
}

// fingerprintFor changes whenever a saved copy would come out differently.
func (p *Photo) fingerprintFor(s *Settings) string {
	prefix := ""
	if s.Rename {
		prefix, _ = p.namePrefix(s)
	}
	h := sha256.New()
	fmt.Fprintf(h, "%d|%d|%s|%s", p.size, p.modTime, prefix, strings.Join(p.metaArgs(s), "\x00"))
	return hex.EncodeToString(h.Sum(nil)[:12])
}
