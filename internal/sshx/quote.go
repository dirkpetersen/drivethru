package sshx

import "strings"

// shellQuote joins argv into one POSIX shell line, quoting where needed.
func shellQuote(argv []string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = quoteArg(a)
	}
	return strings.Join(parts, " ")
}

func quoteArg(a string) string {
	if a == "" {
		return "''"
	}
	safe := !(a[0] != '-' && strings.IndexByte(a, '=') >= 0)
	for i := 0; i < len(a); i++ {
		if !isSafeByte(a[i]) {
			safe = false
			break
		}
	}
	if safe {
		return a
	}
	return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
}

func isSafeByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("@%_+=:,./-", c) >= 0
}

// ErrLockBusy means another process holds the lock (LockFile).
var ErrLockBusy = errLockBusy

// LockFile takes an exclusive, non-blocking lock on path and returns the
// function that releases it. The tray uses it to run only once per user.
func LockFile(path string) (func(), error) { return lockFile(path) }
