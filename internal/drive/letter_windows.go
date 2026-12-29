package drive

import "golang.org/x/sys/windows"

// FreeLetter is the first free drive letter, counting down from T.
func FreeLetter() string {
	used, err := windows.GetLogicalDrives()
	if err != nil {
		return "T"
	}
	return pickLetter(used)
}
