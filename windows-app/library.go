package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	outputFolderName = "Tagged Photos"
	// oldOutputFolderName was used up to version 1.2.
	oldOutputFolderName = "To Upload"
)

var photoExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".tif": true, ".tiff": true, ".heic": true,
}

// session is what the app remembers about one folder of photos.
type session struct {
	Day    DayCode                `json:"day"`
	Output string                 `json:"output"`
	Photos map[string]savedRecord `json:"photos"` // by path relative to the folder
}

type savedRecord struct {
	Edit        Edit   `json:"edit"`
	Output      string `json:"output,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

type library struct {
	mu       sync.Mutex
	dataDir  string
	exiftool string
	notify   func(kind string, v any)

	settings Settings
	numbers  map[string]string // issued file stem -> identity of the photo that has it
	folder   string
	output   string
	photos   []*Photo
	ignored  int // files in the folder this app does not handle, such as raw and video
	busy     bool
	stop     bool

	tools  *toolPool
	blocks blockCache
}

type stateView struct {
	Settings Settings `json:"settings"`
	Version  string   `json:"version"`
	Folder   string   `json:"folder"`
	Output   string   `json:"output"`
	Photos   []*Photo `json:"photos"`
	Ignored  int      `json:"ignored"`
	// Removable is set when copies would go to a memory card or USB stick.
	Removable bool `json:"removable"`
	Busy      bool `json:"busy"`
}

func newLibrary(dataDir, exiftool string, notify func(string, any)) (*library, error) {
	l := &library{dataDir: dataDir, exiftool: exiftool, notify: notify, settings: defaultSettings(), numbers: map[string]string{},
		tools: newToolPool(exiftool), blocks: blockCache{done: map[[32]byte]*blockEntry{}}}
	if err := readJSON(filepath.Join(dataDir, "settings.json"), &l.settings); err != nil {
		return nil, err
	}
	l.settings.Day = ""
	l.settings.migrate()
	return l, readJSON(filepath.Join(dataDir, "numbers.json"), &l.numbers)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s is damaged: %w", path, err)
	}
	return nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (l *library) sessionPath() string {
	key := l.folder
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(l.dataDir, "sessions", hex.EncodeToString(sum[:10])+".json")
}

func (l *library) persistSession() error {
	s := session{Day: l.settings.Day, Output: l.output, Photos: map[string]savedRecord{}}
	for _, p := range l.photos {
		s.Photos[p.Rel] = savedRecord{Edit: p.Edit, Output: p.Output, Fingerprint: p.fingerprint}
	}
	return writeJSON(l.sessionPath(), s)
}

func (l *library) view() stateView {
	l.refreshSaved()
	photos := l.photos
	if photos == nil {
		photos = []*Photo{}
	}
	return stateView{Settings: l.settings, Version: version(), Folder: l.folder, Output: l.output, Photos: photos, Ignored: l.ignored, Busy: l.busy, Removable: l.output != "" && onRemovable(l.output)}
}

func (l *library) refreshSaved() {
	for _, p := range l.photos {
		p.Saved = p.upToDate(&l.settings)
	}
}

// clear forgets everything remembered on this computer. Photos and saved copies
// are left alone.
func (l *library) clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy {
		return errors.New("wait for the current job to finish first")
	}
	for _, name := range []string{"settings.json", "numbers.json", "sessions"} {
		if err := os.RemoveAll(filepath.Join(l.dataDir, name)); err != nil {
			return fmt.Errorf("couldn't clear everything: %w", err)
		}
	}
	l.settings, l.numbers = defaultSettings(), map[string]string{}
	l.folder, l.output, l.photos, l.ignored = "", "", nil, 0
	return nil
}

// version is the commit this build was made from.
var version = sync.OnceValue(func() string {
	info, _ := debug.ReadBuildInfo()
	v := map[string]string{}
	if info != nil {
		for _, s := range info.Settings {
			v[s.Key] = s.Value
		}
	}
	if len(v["vcs.revision"]) < 7 || len(v["vcs.time"]) < 10 {
		return "unknown"
	}
	later := ""
	if v["vcs.modified"] == "true" {
		later = ", with later changes"
	}
	return fmt.Sprintf("%s (%s%s)", v["vcs.time"][:10], v["vcs.revision"][:7], later)
})

// open scans a folder and restores any earlier work on it.
func (l *library) open(folder string) error {
	folder = filepath.Clean(strings.Trim(strings.TrimSpace(folder), `"`))
	if st, err := os.Stat(folder); err != nil || !st.IsDir() {
		return fmt.Errorf("can't open the folder %s", folder)
	}
	l.mu.Lock()
	if l.busy {
		l.mu.Unlock()
		return errors.New("wait for the current job to finish first")
	}
	l.busy = true
	app := l.settings.App
	l.mu.Unlock()
	defer func() { l.mu.Lock(); l.busy = false; l.mu.Unlock() }()

	next := &library{dataDir: l.dataDir, folder: folder}
	sess := session{Photos: map[string]savedRecord{}}
	if err := readJSON(next.sessionPath(), &sess); err != nil {
		return err
	}
	// A folder picked with Change is kept; the usual one follows its current name.
	if sess.Output == "" || strings.EqualFold(filepath.Dir(sess.Output), folder) && app.isOutput(filepath.Base(sess.Output)) {
		sess.Output = filepath.Join(folder, app.Folder)
	}
	photos, ignored, err := scan(folder, sess.Output, app)
	if err != nil {
		return err
	}
	if err := l.loadMeta(photos); err != nil {
		return err
	}
	sort.SliceStable(photos, func(i, j int) bool {
		a, b := photos[i], photos[j]
		if a.Taken != b.Taken {
			if a.Taken == "" || b.Taken == "" {
				return b.Taken == ""
			}
			return a.Taken < b.Taken
		}
		if a.subsec != b.subsec {
			return a.subsec < b.subsec
		}
		return a.Rel < b.Rel
	})
	for i, p := range photos {
		p.ID = i
		if rec, ok := sess.Photos[p.Rel]; ok {
			p.Edit = rec.Edit
			p.Edit.Day = l.settings.currentCode(p.Edit.Day)
			if rec.Output != "" {
				if _, err := os.Stat(filepath.Join(sess.Output, rec.Output)); err == nil {
					p.Output, p.fingerprint = rec.Output, rec.Fingerprint
				}
			}
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.folder, l.output, l.photos, l.ignored = folder, sess.Output, photos, ignored
	l.settings.Day = l.settings.currentCode(sess.Day)
	go l.tools.warm()
	return nil
}

func scan(folder, output string, app AppSettings) (photos []*Photo, ignored int, err error) {
	err = filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == folder {
				return err
			}
			return nil // an unreadable subfolder shouldn't block the rest
		}
		if d.IsDir() {
			if path != folder && (path == output || app.isOutput(d.Name()) || strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "$")) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		if !photoExts[strings.ToLower(filepath.Ext(path))] {
			ignored++
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(folder, path)
		photos = append(photos, &Photo{Rel: filepath.ToSlash(rel), path: path, size: info.Size(), modTime: info.ModTime().Unix(), Keywords: []string{}})
		return nil
	})
	return photos, ignored, err
}

func workers() int { return max(2, min(6, runtime.NumCPU())) }

// loadMeta reads existing metadata in batches on several ExifTool processes.
func (l *library) loadMeta(photos []*Photo) error {
	const batch = 60
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
		done  int
	)
	sem := make(chan struct{}, workers())
	for i := 0; i < len(photos); i += batch {
		part := photos[i:min(i+batch, len(photos))]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			files := make([]string, len(part))
			for i, p := range part {
				files[i] = filepath.ToSlash(p.path)
			}
			meta, err := readMeta(l.exiftool, files)
			for i, p := range part {
				p.load(meta[files[i]])
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil && first == nil {
				first = err
			}
			done += len(part)
			l.notify("reading", map[string]int{"done": done, "total": len(photos)})
		}()
	}
	wg.Wait()
	return first
}

type saveFailure struct {
	ID     int    `json:"id"`
	Reason string `json:"reason"`
}

type saveResult struct {
	Saved     int           `json:"saved"`
	Unchanged int           `json:"unchanged"`
	Removed   int           `json:"removed"`
	Stopped   bool          `json:"stopped"`
	Failures  []saveFailure `json:"failures"`
	Output    string        `json:"output"`
	Seconds   float64       `json:"seconds"`
}

type saveJob struct {
	photo  Photo // a copy, so edits made while saving can't tear a write
	target string
	print  string
	args   []string
}

// save writes finished copies of the tagged photos. Originals are only ever
// read.
func (l *library) save() (saveResult, error) {
	res := saveResult{Failures: []saveFailure{}}
	started := time.Now()
	l.mu.Lock()
	if l.busy || l.folder == "" {
		l.mu.Unlock()
		return res, errors.New("open a folder first, or wait for the current job to finish")
	}
	if err := os.MkdirAll(l.output, 0o755); err != nil {
		l.mu.Unlock()
		return res, fmt.Errorf("can't create the output folder: %w", err)
	}
	l.busy, l.stop = true, false
	res.Output = l.output
	jobs := l.plan(&res)
	err := errors.Join(writeJSON(filepath.Join(l.dataDir, "numbers.json"), l.numbers), l.persistSession())
	output := l.output
	l.mu.Unlock()
	defer func() { l.mu.Lock(); l.busy = false; l.mu.Unlock() }()
	if err != nil {
		return res, err
	}

	queue := make(chan saveJob)
	var wg sync.WaitGroup
	done := 0
	finish := func(j saveJob, err error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		done++
		if err != nil {
			res.Failures = append(res.Failures, saveFailure{j.photo.ID, err.Error()})
		} else {
			res.Saved++
			l.photos[j.photo.ID].fingerprint = j.print
		}
		l.notify("saving", map[string]int{"done": done, "total": len(jobs)})
	}
	count := workers()
	if onRemovable(output) {
		count = 2 // cards and sticks slow down when written to in parallel
	}
	for range min(count, max(1, len(jobs))) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range queue {
				finish(j, l.writeCopy(j, filepath.Join(output, j.target)))
			}
		}()
	}
	for _, j := range jobs {
		l.mu.Lock()
		stop := l.stop
		l.mu.Unlock()
		if stop {
			res.Stopped = true
			break
		}
		queue <- j
	}
	close(queue)
	wg.Wait()

	l.mu.Lock()
	defer l.mu.Unlock()
	res.Seconds = time.Since(started).Seconds()
	return res, l.persistSession()
}

// plan names every output and lists the photos that need writing.
func (l *library) plan(res *saveResult) []saveJob {
	taken := map[string]bool{} // lower-case stems in use in the output folder
	if entries, err := os.ReadDir(l.output); err == nil {
		for _, e := range entries {
			taken[strings.ToLower(stem(e.Name()))] = true
		}
	}
	own := func(p *Photo) string { return strings.ToLower(stem(p.Output)) }
	var todo []*Photo
	for _, p := range l.photos {
		if !p.wanted(&l.settings) {
			if p.Output != "" {
				// The copy would otherwise still be sitting with the tagged photos.
				if err := os.Remove(filepath.Join(l.output, p.Output)); err == nil || errors.Is(err, fs.ErrNotExist) {
					delete(taken, own(p))
					p.Output, p.fingerprint = "", ""
					res.Removed++
				} else {
					res.Failures = append(res.Failures, saveFailure{p.ID, "couldn't remove the copy that's no longer wanted: " + err.Error()})
				}
			}
			continue
		}
		if why := p.problem(&l.settings); why != "" {
			res.Failures = append(res.Failures, saveFailure{p.ID, why})
			continue
		}
		if p.Output != "" && p.fingerprint == p.fingerprintFor(&l.settings) {
			if _, err := os.Stat(filepath.Join(l.output, p.Output)); err == nil {
				res.Unchanged++
				continue
			}
		}
		todo = append(todo, p)
	}

	// Photos with a camera number claim it first; the rest fill in from 0001.
	names := map[int]string{}
	assign := func(p *Photo, name string) {
		names[p.ID] = name
		taken[strings.ToLower(name)] = true
	}
	free := func(p *Photo, name string) bool {
		owner, issued := l.numbers[name]
		if issued && owner != p.identity() {
			return false
		}
		return !taken[strings.ToLower(name)]
	}
	for _, p := range todo {
		if l.settings.Rename {
			prefix, _ := p.namePrefix(&l.settings)
			if p.Output != "" && strings.HasPrefix(stem(p.Output), prefix) {
				names[p.ID] = stem(p.Output)
			}
		} else if p.Output != "" && strings.EqualFold(stem(p.Output), stem(filepath.Base(p.path))) {
			names[p.ID] = stem(p.Output)
		}
	}
	for _, p := range todo {
		if names[p.ID] != "" {
			continue
		}
		if l.settings.Rename {
			prefix, _ := p.namePrefix(&l.settings)
			if n, ok := cameraNumber(filepath.Base(p.path)); ok {
				if name := fmt.Sprintf("%s%04d", prefix, n); free(p, name) {
					assign(p, name)
				}
			}
			continue
		}
		base := stem(filepath.Base(p.path))
		name := base
		for n := 2; taken[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		assign(p, name)
	}
	next := map[string]int{}
	var jobs []saveJob
	for _, p := range todo {
		if names[p.ID] == "" {
			prefix, _ := p.namePrefix(&l.settings)
			for {
				next[prefix]++
				if name := fmt.Sprintf("%s%04d", prefix, next[prefix]); free(p, name) {
					assign(p, name)
					break
				}
			}
		}
		if l.settings.Rename {
			l.numbers[names[p.ID]] = p.identity()
		}
		target := names[p.ID] + p.ext()
		if p.Output != "" && p.Output != target {
			// Renamed since the last save, e.g. a corrected day: the old copy goes.
			os.Remove(filepath.Join(l.output, p.Output))
		}
		p.Output, p.fingerprint = target, ""
		jobs = append(jobs, saveJob{photo: *p, target: target, print: p.fingerprintFor(&l.settings), args: p.metaArgs(&l.settings)})
	}
	return jobs
}

func stem(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

// writeCopy saves one photo, quickly if its format allows.
func (l *library) writeCopy(j saveJob, dst string) error {
	switch j.photo.ext() {
	case ".jpg", ".jpeg":
		// Removing coordinates means rebuilding the EXIF block, not adding to it.
		if !slices.Contains(j.args, stripGPSArg) {
			if err := l.fastCopy(j.photo.path, dst, j.args, false); !errors.Is(err, errSlowPath) {
				return err
			}
		}
	}
	err := l.tools.copyWith(j.photo.path, dst, j.args)
	if err == nil {
		return nil
	}
	switch j.photo.ext() {
	case ".jpg", ".jpeg":
		// ExifTool refuses photos whose camera details are damaged.
		if !slices.Contains(j.args, stripGPSArg) && l.fastCopy(j.photo.path, dst, j.args, true) == nil {
			return nil
		}
	}
	return err
}

func firstProblem(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if msg, ok := strings.CutPrefix(strings.TrimSpace(line), "Error: "); ok {
			if i := strings.LastIndex(msg, " - "); i > 0 {
				msg = msg[:i]
			}
			return msg
		}
	}
	if s := strings.TrimSpace(out); s != "" {
		return s
	}
	return "ExifTool wrote nothing"
}
