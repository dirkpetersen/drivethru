//go:build !windows

package main

import (
	"os/exec"
	"runtime"
)

const windowsNames = false

func setExplorer(string) error { return nil }
func clearExplorer()           {}
func allowFront()              {}

func openFolder(dir string) error { return openFile(dir) }

// openFile opens name in the program for its type.
func openFile(name string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", name).Run()
	}
	return exec.Command("xdg-open", name).Start()
}
