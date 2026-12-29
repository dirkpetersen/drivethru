//go:build !windows

package drive

// fuseOptions: only WinFsp needs extra options.
func fuseOptions() ([]string, error) { return nil, nil }
