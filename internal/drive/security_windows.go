package drive

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// fuseOptions returns the WinFsp options that rclone has no setting for.
//
// FileSecurity names the signed-in account and its primary group as owner and
// group, and gives the account, SYSTEM and Administrators full access to
// every file and folder. Without it WinFsp derives permissions
// from file modes and an owner it looks up from a Unix-style ID. When the
// user's account and the computer are in different Windows domains that
// lookup names the wrong owner, so the user only gets the "Everyone" rights.
// These lack "write extended attributes", which Office asks for: files then
// open read-only and cannot be saved under their own name. The server still
// decides what the user may really do.
//
// dothidden gives files and folders whose names start with a dot the Windows
// attribute "hidden", so Explorer shows them only with "Hidden items" on.
func fuseOptions() ([]string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("looking up your Windows account: %w", err)
	}
	g, err := windows.GetCurrentProcessToken().GetTokenPrimaryGroup()
	if err != nil {
		return nil, fmt.Errorf("looking up your Windows group: %w", err)
	}
	user, group := u.User.Sid.String(), g.PrimaryGroup.String()
	return []string{
		"FileSecurity=O:" + user + "G:" + group + "D:P(A;;FA;;;" + user + ")(A;;FA;;;SY)(A;;FA;;;BA)",
		"dothidden",
	}, nil
}
