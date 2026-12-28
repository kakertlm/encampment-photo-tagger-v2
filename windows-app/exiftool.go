package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const exiftoolVersion = "13.71"

// locateExiftool returns a runnable ExifTool, unpacking the bundled copy the
// first time the app runs on a machine.
func locateExiftool(dataDir string) (string, error) {
	if len(exiftoolZip) == 0 {
		if p := os.Getenv("EXIFTOOL"); p != "" {
			return p, nil
		}
		return exec.LookPath("exiftool")
	}
	dir := filepath.Join(dataDir, "exiftool-"+exiftoolVersion)
	exe := filepath.Join(dir, "exiftool.exe")
	if _, err := os.Stat(exe); err == nil {
		return exe, nil
	}
	// Unpack beside the final location and rename, so an interrupted first run
	// never leaves a half-unpacked copy that looks complete.
	tmp, err := os.MkdirTemp(dataDir, "unpack-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := unzip(exiftoolZip, tmp); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dir); err != nil {
		if _, statErr := os.Stat(exe); statErr == nil {
			return exe, nil
		}
		return "", err
	}
	return exe, nil
}

func unzip(data []byte, dest string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		if !filepath.IsLocal(f.Name) {
			return fmt.Errorf("unexpected path %q in bundle", f.Name)
		}
		target := filepath.Join(dest, filepath.FromSlash(f.Name))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := unzipFile(f, target); err != nil {
			return err
		}
	}
	return nil
}

func unzipFile(f *zip.File, target string) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, r); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

type rawMeta map[string]any

func (m rawMeta) str(keys ...string) string {
	for _, k := range keys {
		switch v := m[k].(type) {
		case nil:
		case []any:
			parts := make([]string, len(v))
			for i, x := range v {
				parts[i] = fmt.Sprint(x)
			}
			if s := strings.TrimSpace(strings.Join(parts, "; ")); s != "" {
				return s
			}
		default:
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
				return s
			}
		}
	}
	return ""
}

func (m rawMeta) list(keys ...string) []string {
	var out []string
	for _, k := range keys {
		switch v := m[k].(type) {
		case nil:
		case []any:
			for _, x := range v {
				out = append(out, fmt.Sprint(x))
			}
		default:
			out = append(out, fmt.Sprint(v))
		}
	}
	return out
}

// readMeta reads the fields the app cares about for a batch of files.
func readMeta(exe string, files []string) (map[string]rawMeta, error) {
	args := []string{
		"-j", "-G1", "-n", "-q", "-fast", "-api", "struct=0",
		"-charset", "filename=utf8", "-charset", "iptc=utf8",
		"-XMP-dc:Title", "-XMP-dc:Description", "-XMP-dc:Subject", "-XMP-dc:Creator",
		"-IPTC:Caption-Abstract", "-IPTC:Keywords",
		"-IFD0:ImageDescription", "-IFD0:XPKeywords", "-IFD0:Orientation",
		"-ExifIFD:DateTimeOriginal", "-ExifIFD:CreateDate", "-ExifIFD:SubSecTimeOriginal",
	}
	args = append(args, files...)
	cmd := exec.Command(exe, "-@", "-")
	hideWindow(cmd)
	cmd.Stdin = strings.NewReader(strings.Join(args, "\n") + "\n")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	runErr := cmd.Run() // non-zero when any single file is unreadable; use what came back
	var rows []rawMeta
	dec := json.NewDecoder(&out)
	dec.UseNumber()
	if err := dec.Decode(&rows); err != nil {
		if runErr != nil {
			return nil, fmt.Errorf("ExifTool: %w: %s", runErr, strings.TrimSpace(errb.String()))
		}
		return nil, err
	}
	res := make(map[string]rawMeta, len(rows))
	for _, r := range rows {
		res[filepath.ToSlash(fmt.Sprint(r["SourceFile"]))] = r
	}
	return res, nil
}

// writer keeps one ExifTool process alive, which avoids paying its start-up
// time for every photo.
type writer struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
	pr  *os.File
}

func newWriter(exe string) (*writer, error) {
	cmd := exec.Command(exe, "-stay_open", "True", "-@", "-")
	hideWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	err = cmd.Start()
	pw.Close()
	if err != nil {
		pr.Close()
		return nil, err
	}
	return &writer{cmd: cmd, in: in, out: bufio.NewReader(pr), pr: pr}, nil
}

func (w *writer) run(args []string) (string, error) {
	if _, err := io.WriteString(w.in, strings.Join(args, "\n")+"\n-execute\n"); err != nil {
		return "", err
	}
	var sb strings.Builder
	for {
		line, err := w.out.ReadString('\n')
		if strings.HasPrefix(line, "{ready") {
			return sb.String(), nil
		}
		sb.WriteString(line)
		if err != nil {
			return sb.String(), errors.New("ExifTool stopped unexpectedly: " + strings.TrimSpace(sb.String()))
		}
	}
}

func (w *writer) close() {
	io.WriteString(w.in, "-stay_open\nFalse\n")
	w.in.Close()
	w.cmd.Wait()
	w.pr.Close()
}

// arg formats one -TAG=VALUE line for ExifTool's argument stream. Values with
// line breaks use its C-string form, because arguments are newline-delimited.
func arg(tag, value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	if !strings.ContainsAny(value, "\n\r") {
		return "-" + tag + "=" + value
	}
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, `@`, `\@`, "\n", `\n`, "\r", `\n`)
	return "#[CSTR]-" + tag + "=" + esc.Replace(value)
}

// toolPool keeps ExifTool processes running between saves, since starting one
// is slow on Windows.
type toolPool struct {
	exe  string
	idle chan *writer
}

func newToolPool(exe string) *toolPool { return &toolPool{exe: exe, idle: make(chan *writer, 8)} }

func (p *toolPool) get() (*writer, error) {
	select {
	case w := <-p.idle:
		return w, nil
	default:
		return newWriter(p.exe)
	}
}

func (p *toolPool) put(w *writer) {
	select {
	case p.idle <- w:
	default:
		w.close()
	}
}

// warm starts one process ahead of the first save.
func (p *toolPool) warm() {
	if len(p.idle) > 0 {
		return
	}
	if w, err := newWriter(p.exe); err == nil {
		p.put(w)
	}
}

func (p *toolPool) close() {
	for {
		select {
		case w := <-p.idle:
			w.close()
		default:
			return
		}
	}
}

// copyWith produces dst from src plus metadata, replacing dst only once the
// new file is complete.
func (p *toolPool) copyWith(src, dst string, meta []string) error {
	w, err := p.get()
	if err != nil {
		return err
	}
	part := partialName(dst)
	os.Remove(part)
	defer os.Remove(part)
	args := []string{"-charset", "filename=utf8", "-charset", "iptc=utf8", "-P"}
	args = append(args, meta...)
	args = append(args, "-o", filepath.ToSlash(part), filepath.ToSlash(src))
	out, err := w.run(args)
	if err != nil {
		w.close()
		return err
	}
	p.put(w)
	if st, err := os.Stat(part); err != nil || st.Size() == 0 {
		return errors.New(firstProblem(out))
	}
	return os.Rename(part, dst)
}

func partialName(dst string) string {
	return strings.TrimSuffix(dst, filepath.Ext(dst)) + ".partial" + filepath.Ext(dst)
}
