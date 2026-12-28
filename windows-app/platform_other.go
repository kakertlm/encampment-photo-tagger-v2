//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

func hideWindow(c *exec.Cmd) {}

func browserCandidates() []string {
	return []string{"/usr/bin/google-chrome", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"}
}

func openDefault(target string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", target).Start()
	}
	return exec.Command("xdg-open", target).Start()
}

func openFolder(path string) error { return openDefault(path) }

func fatalBox(msg string) { fmt.Fprintln(os.Stderr, msg) }

func foregroundWindow() uintptr { return 0 }

func onRemovable(string) bool { return false }
