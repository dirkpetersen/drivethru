// Package autostart starts DriveThru when the user logs in: a Run registry
// value on Windows, a LaunchAgent on macOS, an XDG autostart entry on Linux.
// Current user only; no administrator rights.
package autostart

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const name = "DriveThru"

// file is the macOS or Linux file that turns autostart on.
func file() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "LaunchAgents", "io.github.dirkpetersen.drivethru.plist"), nil
	}
	if d := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "autostart", "drivethru.desktop"), nil
	}
	return filepath.Join(home, ".config", "autostart", "drivethru.desktop"), nil
}

// content is the file's text for exe.
func content(goos, exe string) string {
	if goos == "darwin" {
		r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
		return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>io.github.dirkpetersen.drivethru</string>
<key>ProgramArguments</key><array><string>` + r.Replace(exe) + `</string></array>
<key>RunAtLoad</key><true/>
</dict></plist>
`
	}
	q := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, "%", "%%")
	return "[Desktop Entry]\nType=Application\nName=" + name + "\nExec=\"" + q.Replace(exe) + "\"\nX-GNOME-Autostart-enabled=true\nTerminal=false\n"
}
