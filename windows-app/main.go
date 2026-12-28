// Encampment Photo Tagger tags, renames and copies encampment photos so they
// are ready to upload to SmugMug.
package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ncruces/zenity"
)

const appName = "Encampment Photo Tagger"

//go:embed ui
var uiFiles embed.FS

type server struct {
	lib    *library
	thumbs *thumbCache
	token  string
	host   string

	mu       sync.Mutex
	clients  map[chan []byte]bool
	lastSeen time.Time
}

func main() {
	if err := run(); err != nil {
		fatalBox(err.Error())
		os.Exit(1)
	}
}

func run() error {
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dataDir := filepath.Join(base, "EncampmentPhotoTagger")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	tool, err := locateExiftool(dataDir)
	if err != nil {
		return fmt.Errorf("couldn't set up ExifTool, which writes the photo details: %w", err)
	}
	s := &server{thumbs: newThumbCache(), clients: map[chan []byte]bool{}, lastSeen: time.Now()}
	if s.lib, err = newLibrary(dataDir, tool, s.broadcast); err != nil {
		return err
	}
	defer s.lib.tools.close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	key := make([]byte, 16)
	rand.Read(key)
	s.token, s.host = hex.EncodeToString(key), ln.Addr().String()
	url := fmt.Sprintf("http://%s/?key=%s", s.host, s.token)
	if os.Getenv("EPT_NO_WINDOW") != "" {
		fmt.Println(url)
	} else {
		openWindow(url, dataDir)
	}
	srv := &http.Server{Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second}
	go s.exitWhenClosed(srv)
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// openWindow shows the interface in its own Edge or Chrome window, or in the
// default browser if neither is installed.
func openWindow(url, dataDir string) {
	for _, exe := range browserCandidates() {
		if _, err := os.Stat(exe); err != nil {
			continue
		}
		cmd := exec.Command(exe, "--app="+url, "--user-data-dir="+filepath.Join(dataDir, "window"),
			"--no-first-run", "--no-default-browser-check", "--disable-background-mode", "--window-size=1400,900")
		if cmd.Start() == nil {
			go cmd.Wait()
			return
		}
	}
	if err := openDefault(url); err != nil {
		fatalBox("Open this address in a web browser on this computer:\n" + url)
	}
}

// exitWhenClosed ends the program once its window has been gone a few seconds.
func (s *server) exitWhenClosed(srv *http.Server) {
	started := time.Now()
	connected := false
	for range time.Tick(time.Second) {
		s.mu.Lock()
		open, last := len(s.clients) > 0, s.lastSeen
		s.mu.Unlock()
		if open {
			connected = true
			continue
		}
		s.lib.mu.Lock()
		busy := s.lib.busy
		s.lib.mu.Unlock()
		if busy || (!connected && time.Since(started) < 3*time.Minute) || time.Since(last) < 8*time.Second {
			continue
		}
		srv.Close()
		return
	}
}

func (s *server) broadcast(kind string, v any) {
	b, _ := json.Marshal(map[string]any{"kind": kind, "data": v})
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.clients {
		select {
		case c <- b:
		default: // progress only; a slow window can miss one
		}
	}
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	ui, _ := fs.Sub(uiFiles, "ui")
	mux.Handle("GET /", http.FileServerFS(ui))
	mux.HandleFunc("GET /api/events", s.events)
	mux.HandleFunc("GET /thumb/{id}", s.thumb)
	mux.HandleFunc("GET /full/{id}", s.full)
	mux.HandleFunc("GET /api/state", s.api(func(*http.Request) (any, error) { return s.state(), nil }))
	mux.HandleFunc("POST /api/open", s.api(s.open))
	mux.HandleFunc("POST /api/output", s.api(s.chooseOutput))
	mux.HandleFunc("POST /api/settings", s.api(s.saveSettings))
	mux.HandleFunc("POST /api/edits", s.api(s.saveEdits))
	mux.HandleFunc("POST /api/save", s.api(func(*http.Request) (any, error) {
		res, err := s.lib.save()
		return map[string]any{"result": res, "state": s.state()}, err
	}))
	mux.HandleFunc("POST /api/stop", s.api(func(*http.Request) (any, error) {
		s.lib.mu.Lock()
		s.lib.stop = true
		s.lib.mu.Unlock()
		return nil, nil
	}))
	mux.HandleFunc("POST /api/clear", s.api(func(*http.Request) (any, error) {
		s.thumbs.clear()
		return nil, s.lib.clear()
	}))
	mux.HandleFunc("POST /api/reveal", s.api(func(*http.Request) (any, error) {
		s.lib.mu.Lock()
		dir := s.lib.output
		s.lib.mu.Unlock()
		return nil, openFolder(dir)
	}))
	return s.guard(mux)
}

// guard keeps web pages and other programs on the computer out: only the window
// this run opened knows the key.
func (s *server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/" && r.URL.Query().Get("key") == s.token {
			http.SetCookie(w, &http.Cookie{Name: "key", Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		} else if c, err := r.Cookie("key"); err != nil || c.Value != s.token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'")
		next.ServeHTTP(w, r)
	})
}

func (s *server) api(fn func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(r)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			v = map[string]string{"error": err.Error()}
		}
		json.NewEncoder(w).Encode(v)
	}
}

// state is encoded under the lock, since the photos in it are shared.
func (s *server) state() json.RawMessage {
	s.lib.mu.Lock()
	defer s.lib.mu.Unlock()
	b, _ := json.Marshal(s.lib.view())
	return b
}

func (s *server) events(w http.ResponseWriter, r *http.Request) {
	c := make(chan []byte, 64)
	s.mu.Lock()
	s.clients[c] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.clients, c)
		s.lastSeen = time.Now()
		s.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	flush := http.NewResponseController(w)
	fmt.Fprint(w, ": hello\n\n")
	flush.Flush()
	ping := time.NewTicker(5 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-c:
			fmt.Fprintf(w, "data: %s\n\n", b)
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
		}
		if flush.Flush() != nil {
			return
		}
	}
}

func pick(title, start string) (string, error) {
	opts := []zenity.Option{zenity.Directory(), zenity.Title(title)}
	if owner := foregroundWindow(); owner != 0 {
		// Without an owner, Windows opens the dialog behind the app's window.
		opts = append(opts, zenity.Attach(owner))
	}
	if start != "" {
		opts = append(opts, zenity.Filename(start+string(filepath.Separator)))
	}
	dir, err := zenity.SelectFile(opts...)
	if errors.Is(err, zenity.ErrCanceled) {
		return "", nil
	}
	return dir, err
}

// open loads the given folder, or asks for one when no path is sent.
func (s *server) open(r *http.Request) (any, error) {
	var in struct{ Path string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return nil, err
	}
	if in.Path == "" {
		s.lib.mu.Lock()
		start := s.lib.folder
		s.lib.mu.Unlock()
		dir, err := pick("Choose the folder of photos", start)
		if err != nil {
			return nil, err
		}
		if dir == "" {
			return map[string]bool{"cancelled": true}, nil
		}
		in.Path = dir
	}
	if err := s.lib.open(in.Path); err != nil {
		return nil, err
	}
	s.thumbs.clear()
	return s.state(), nil
}

func (s *server) chooseOutput(r *http.Request) (any, error) {
	var in struct{ Path string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return nil, err
	}
	s.lib.mu.Lock()
	start, folder := s.lib.output, s.lib.folder
	s.lib.mu.Unlock()
	if folder == "" {
		return nil, errors.New("open a folder first")
	}
	if in.Path == "" {
		if _, err := os.Stat(start); err != nil {
			start = folder
		}
		dir, err := pick("Choose where finished copies go", start)
		if err != nil {
			return nil, err
		}
		if dir == "" {
			return map[string]bool{"cancelled": true}, nil
		}
		in.Path = dir
	}
	dir := filepath.Clean(in.Path)
	if strings.EqualFold(dir, folder) {
		return nil, errors.New("choose a different folder from the originals, so they stay untouched")
	}
	s.lib.mu.Lock()
	if s.lib.busy {
		s.lib.mu.Unlock()
		return nil, errors.New("wait for the current job to finish first")
	}
	if dir != s.lib.output {
		s.lib.output = dir
		for _, p := range s.lib.photos {
			p.Output, p.fingerprint = "", ""
		}
	}
	err := s.lib.persistSession()
	s.lib.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return s.state(), nil
}

func (s *server) saveSettings(r *http.Request) (any, error) {
	var in Settings
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return nil, err
	}
	in.Title, in.Year, in.Code = strings.TrimSpace(in.Title), strings.TrimSpace(in.Year), strings.ToUpper(strings.TrimSpace(in.Code))
	if strings.ContainsAny(in.Year+in.Code, `\/:*?"<>|`) {
		return nil, errors.New(`the year and code go into file names, so they can't contain \ / : * ? " < > |`)
	}
	if in.Rename && (in.Year == "" || in.Code == "") {
		return nil, errors.New("renaming needs a year and an event code")
	}
	seen := map[int]bool{}
	for _, p := range in.Photographers {
		if p.Number < 1 || strings.TrimSpace(p.Name) == "" || seen[p.Number] {
			return nil, fmt.Errorf("each photographer needs a name and a number of their own (check P%d)", p.Number)
		}
		seen[p.Number] = true
	}
	if err := checkDays(in.Days); err != nil {
		return nil, err
	}
	if in.dayIndex(in.Day) < 0 {
		in.Day = "" // the folder's day was removed or given a new code
	}
	in.BaseTags, in.Activities, in.Units = mergeTags(in.BaseTags), mergeTags(in.Activities), mergeTags(in.Units)
	s.lib.mu.Lock()
	if err := in.App.update(s.lib.settings.App); err != nil {
		s.lib.mu.Unlock()
		return nil, err
	}
	s.lib.settings = in
	err := writeJSON(filepath.Join(s.lib.dataDir, "settings.json"), in)
	if err == nil && s.lib.folder != "" {
		err = s.lib.persistSession()
	}
	s.lib.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return s.state(), nil
}

// checkDays allows a code to cover several dates, except arrival day, which the
// dates are counted from.
func checkDays(days []Day) error {
	arrivals := 0
	for _, d := range days {
		if d.Code == "" || strings.ContainsAny(string(d.Code), `\/:*?"<>|. `) {
			return fmt.Errorf("each day needs a short code that works in a file name (check %q)", d.Code)
		}
		if d.Code == arrivalCode {
			arrivals++
		}
	}
	if arrivals != 1 {
		return fmt.Errorf("keep exactly one %s line, because it marks arrival day", arrivalCode)
	}
	return nil
}

// saveEdits replaces the edits on the listed photos and returns which photos
// are still up to date with their saved copies.
func (s *server) saveEdits(r *http.Request) (any, error) {
	var in struct {
		Folder string
		Edits  map[int]Edit
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return nil, err
	}
	s.lib.mu.Lock()
	defer s.lib.mu.Unlock()
	if in.Folder != s.lib.folder {
		return nil, errors.New("a different folder is open now")
	}
	saved := map[int]bool{}
	for id, e := range in.Edits {
		if id < 0 || id >= len(s.lib.photos) {
			return nil, errors.New("unknown photo")
		}
		p := s.lib.photos[id]
		e.Tags = mergeTags(e.Tags)
		if p.Taken != "" {
			e.Taken = "" // never override the camera
		}
		p.Edit = e
		p.Saved = p.upToDate(&s.lib.settings)
		saved[id] = p.Saved
	}
	return map[string]any{"saved": saved}, s.lib.persistSession()
}

func (s *server) photo(r *http.Request) (path string, orientation int, ok bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	s.lib.mu.Lock()
	defer s.lib.mu.Unlock()
	if err != nil || id < 0 || id >= len(s.lib.photos) {
		return "", 0, false
	}
	return s.lib.photos[id].path, s.lib.photos[id].orientation, true
}

func (s *server) thumb(w http.ResponseWriter, r *http.Request) {
	path, orientation, ok := s.photo(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	b, err := s.thumbs.get(path, orientation)
	if err != nil {
		http.Error(w, "no preview", http.StatusUnsupportedMediaType)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(b)
}

func (s *server) full(w http.ResponseWriter, r *http.Request) {
	path, orientation, ok := s.photo(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if ext := strings.ToLower(filepath.Ext(path)); ext == ".tif" || ext == ".tiff" { // browsers can't show these
		b, err := renderJPEG(path, orientation, 2400)
		if err != nil {
			http.Error(w, "no preview", http.StatusUnsupportedMediaType)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(b)
		return
	}
	http.ServeFile(w, r, path)
}
