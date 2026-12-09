//go:build !windows

package main

import (
	"os/exec"
	"runtime"
	"syscall"
)

// detach lets the started copy outlive this process and its terminal.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func trayWord() string {
	if runtime.GOOS == "darwin" {
		return "menu bar"
	}
	return "system tray"
}
