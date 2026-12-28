package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

const createNoWindow = 0x08000000

func hideWindow(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

func browserCandidates() []string {
	var out []string
	for _, app := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			if base := os.Getenv(env); base != "" {
				out = append(out, filepath.Join(base, app))
			}
		}
	}
	return out
}

func openDefault(target string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()
}

func openFolder(path string) error { return exec.Command("explorer.exe", path).Start() }

func fatalBox(msg string) {
	user32 := syscall.NewLazyDLL("user32.dll")
	text, _ := syscall.UTF16PtrFromString(msg)
	title, _ := syscall.UTF16PtrFromString(appName)
	user32.NewProc("MessageBoxW").Call(0, ptr(text), ptr(title), 0x10)
}

// foregroundWindow is the window the user just clicked in: the app's own.
func foregroundWindow() windows.HWND {
	h, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("GetForegroundWindow").Call()
	return windows.HWND(h)
}

// onRemovable reports whether a path is on a memory card or USB stick.
func onRemovable(path string) bool {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	return err == nil && windows.GetDriveType(root) == windows.DRIVE_REMOVABLE
}
