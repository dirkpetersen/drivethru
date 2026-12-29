//go:build !windows

package drive

// FreeLetter: only Windows has drive letters.
func FreeLetter() string { return "" }
