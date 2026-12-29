package install

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
)

// launcher writes the app at app, which only starts exe, so that DriveThru
// has an icon on macOS. exe stays the one copy of the program. It reports
// whether something changed.
func launcher(app, exe string, icon []byte) (bool, error) {
	changed := false
	for _, f := range []struct {
		path string
		data []byte
		perm os.FileMode
	}{
		{"Contents/Info.plist", []byte(launcherPlist), 0o644},
		{"Contents/Resources/DriveThru.icns", icns(icon), 0o644},
		{"Contents/MacOS/DriveThru", []byte("#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", `'\''`) + "'\n"), 0o755},
	} {
		w, err := writeIfDifferent(filepath.Join(app, filepath.FromSlash(f.path)), f.data, f.perm)
		if err != nil {
			return changed, err
		}
		changed = changed || w
	}
	return changed, nil
}

// Without LSArchitecturePriority, macOS takes a script for an Intel program
// and offers to install Rosetta. LSUIElement: no icon in the Dock.
const launcherPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>DriveThru</string>
<key>CFBundleDisplayName</key><string>DriveThru</string>
<key>CFBundleIdentifier</key><string>io.github.dirkpetersen.drivethru.launcher</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>1</string>
<key>CFBundleShortVersionString</key><string>1.0</string>
<key>CFBundleExecutable</key><string>DriveThru</string>
<key>CFBundleIconFile</key><string>DriveThru</string>
<key>LSArchitecturePriority</key><array><string>arm64</string><string>x86_64</string></array>
<key>LSUIElement</key><true/>
</dict></plist>
`

// icns puts a 256 px PNG in Apple's icon format.
func icns(png []byte) []byte {
	var b bytes.Buffer
	b.WriteString("icns")
	binary.Write(&b, binary.BigEndian, uint32(len(png)+16))
	b.WriteString("ic08")
	binary.Write(&b, binary.BigEndian, uint32(len(png)+8))
	b.Write(png)
	return b.Bytes()
}
