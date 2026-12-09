package main

import "os/exec"

// detach does nothing: a Windows process outlives its parent.
func detach(*exec.Cmd) {}

func trayWord() string { return "system tray (bottom right, maybe behind the ^ arrow)" }
