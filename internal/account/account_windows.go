package account

import "golang.org/x/sys/windows"

// principal is the sign-in name, e.g. jane@example.edu ("" when there is none).
func principal() string {
	n := uint32(512)
	b := make([]uint16, n)
	if err := windows.GetUserNameEx(windows.NameUserPrincipal, &b[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(b)
}
