package dialog

import (
	"bufio"
	"context"
	"io"
	"os/exec"
	"strings"
)

// Browse shows a window with a folder tree, the files of the folder and their
// versions, and returns when the user closes it. The window asks for all it
// shows: answer gets a request and returns one Reply. HasBrowse says whether
// this system has such a window.
//
// Requests: "folder ID" (the root is 0), "goto TEXT" (what the user typed),
// "file ID" and "restore FILE VERSION HOW" (HOW is copy, replace or download).
func Browse(ctx context.Context, title, root string, answer func(request string) string) error {
	return browse(ctx, title, root, answer)
}

// Reply joins records of fields into one line. Texts must not have control
// characters.
func Reply(records ...[]string) string {
	r := make([]string, len(records))
	for i, f := range records {
		r[i] = strings.Join(f, "\x1f")
	}
	return strings.Join(r, "\x1e")
}

// converse answers the requests of cmd until it ends.
func converse(ctx context.Context, cmd *exec.Cmd, answer func(string) string) error {
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	r := bufio.NewReader(out)
	for {
		l, err := r.ReadString('\n')
		if err != nil {
			break
		}
		a := strings.ReplaceAll(answer(strings.TrimRight(l, "\r\n")), "\n", " ")
		if _, err := io.WriteString(in, a+"\n"); err != nil {
			break // closed while it waited
		}
	}
	in.Close()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
