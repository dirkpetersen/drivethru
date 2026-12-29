package dialog

import (
	"context"
	"testing"

	"golang.org/x/sys/windows"
)

// TestFormCommandShowsDialog: HideWindow would hide the dialog itself, and
// the app would then wait forever for an answer nobody can give.
func TestFormCommandShowsDialog(t *testing.T) {
	a := formCommand(context.Background(), askScript).SysProcAttr
	if a.HideWindow {
		t.Error("HideWindow is set: the dialog would be invisible")
	}
	if a.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Error("CREATE_NO_WINDOW is not set: a console window would show")
	}
}
