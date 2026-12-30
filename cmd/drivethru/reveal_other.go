//go:build !windows

package main

import "os/exec"

func hideWindow(*exec.Cmd) {}

func selectInExplorer(string) {}
