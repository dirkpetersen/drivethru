package dialog

import (
	"bufio"
	"context"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Answer returns the Reply to a request of a window. ctx ends when the user
// stops it or closes the window.
type Answer func(ctx context.Context, request string) string

// Browse shows a window with a folder tree, the files of the folder and their
// versions, and returns when the user closes it. The window asks for all it
// shows: answer gets a request and returns one Reply. HasBrowse says whether
// this system has such a window.
//
// Requests: "folder ID" (the root is 0), "goto TEXT" (what the user typed),
// "file ID", "restore FILE VERSION HOW" (HOW is copy, replace, download or
// open), "opensnap SNAPSHOT", and for a whole folder "snaps ID", "tree
// SNAPSHOT HOW" and "restoretree HOW" (HOW is copy, missing or download).
//
// win brings the window to the front and shows progress while it is open.
func Browse(ctx context.Context, win *Window, title, root string, answer Answer) error {
	return browse(ctx, win, title, root, answer)
}

// Uploads shows a window with the files that wait for their upload until the
// user closes it. Requests: "list" and "now".
func Uploads(ctx context.Context, win *Window, title string, answer Answer) error {
	return uploads(ctx, win, title, answer)
}

// Window is a window of another process that stays open for a while.
type Window struct {
	mu  sync.Mutex
	pid uint32 // 0 when it is not open

	outMu sync.Mutex
	out   io.Writer // nil when it is not open
	path  string    // to show when it opens
	said  time.Time
}

// Front shows the window in front of all others, also when it is minimized.
// It reports whether there is one.
func (w *Window) Front() bool {
	w.mu.Lock() // so the process cannot end, and its ID name another one
	defer w.mu.Unlock()
	return w.pid != 0 && front(w.pid)
}

func (w *Window) set(pid int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pid = uint32(pid)
}

// Show makes a Browse window go to path, now or when it opens.
func (w *Window) Show(path string) {
	if path == "" {
		return
	}
	w.outMu.Lock()
	defer w.outMu.Unlock()
	if w.out == nil {
		w.path = path
		return
	}
	w.write(Reply([]string{"show"}, []string{clean(path)}))
}

// Progress shows text while an answer takes long, a few times a second at most.
func (w *Window) Progress(text string) {
	w.outMu.Lock()
	defer w.outMu.Unlock()
	if w.out == nil || time.Since(w.said) < 250*time.Millisecond {
		return
	}
	w.said = time.Now()
	w.write(Reply([]string{"progress"}, []string{clean(text)}))
}

func (w *Window) write(line string) error {
	_, err := io.WriteString(w.out, strings.ReplaceAll(line, "\n", " ")+"\n")
	return err
}

func (w *Window) open(out io.Writer) {
	w.outMu.Lock()
	w.out = out
	path := w.path
	w.path = ""
	w.outMu.Unlock()
	if out != nil {
		w.Show(path)
	}
}

func (w *Window) send(line string) error {
	w.outMu.Lock()
	defer w.outMu.Unlock()
	return w.write(line)
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' {
			return ' '
		}
		return r
	}, s)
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

// converse answers the requests of cmd until it ends. The request "stop" has
// no answer: it ends the context of the one before.
func converse(ctx context.Context, win *Window, cmd *exec.Cmd, answer Answer) error {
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
	win.set(cmd.Process.Pid)
	win.open(in)
	type request struct {
		ctx  context.Context
		line string
	}
	requests := make(chan request)
	go func() {
		defer close(requests)
		stop := func() {}
		defer func() { stop() }()
		r := bufio.NewReader(out)
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return
			}
			stop() // the request before is answered, or must end
			if l = strings.TrimRight(l, "\r\n"); l == "stop" {
				continue
			}
			c, cancel := context.WithCancel(ctx)
			stop = cancel
			requests <- request{c, l}
		}
	}()
	for r := range requests {
		if win.send(answer(r.ctx, r.line)) != nil {
			break // closed while it waited
		}
	}
	win.open(nil)
	in.Close()
	for range requests { // Wait must come after the last read
	}
	win.set(0)
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
