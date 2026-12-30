package drive

import (
	"fmt"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"github.com/rclone/rclone/vfs"
)

// homeRule refuses new files and folders in the user's home directory on the
// servers. Files that are there can be edited, also by programs that save
// through a temporary file and a rename. The mounts ask it before a change,
// so a copy fails at once and not when it is uploaded. Names are paths on
// the drive: service/folder/file. A nil rule allows everything.
type homeRule struct {
	inHome  func(dir string) bool // is this folder of the drive in the home directory?
	refused func(name string)     // tells the user; may be nil

	mu   sync.Mutex
	vfs  *vfs.VFS
	gone map[string]time.Time // files that were renamed or deleted a moment ago
}

// goneTime is how long a program may take between moving the old file away
// and putting the new one in its place.
const goneTime = 10 * time.Minute

// temporary matches the files (and, on macOS, folders) that programs make
// while they save, or next to an open file.
var temporary = regexp.MustCompile(`(?i)^(~\$.*|.*\.tmp|[0-9a-f]{8}|\.~lock\..*#|.*~|\..*\.sw[a-z]|4913|\.goutputstream-.*|\._.*|\.DS_Store|\.TemporaryItems|.*\.sb-[0-9a-z-]+|\.fuse_hidden.*|\.nfs\..*|\.#.*|#.*#)$`)

// silent matches what the system itself tries to write.
var silent = regexp.MustCompile(`(?i)^(desktop\.ini|thumbs\.db|autorun\.inf|\.Trash.*|\.Spotlight-.*|\.fseventsd|\.metadata_never_index.*|\.hidden)$`)

func isTemporary(name string) bool {
	for _, part := range strings.Split(name, "/")[1:] { // the first is the service
		if temporary.MatchString(part) {
			return true
		}
	}
	return false
}

func cleanName(name string) string { return strings.Trim(path.Clean("/"+name), "/") }

func (r *homeRule) attach(v *vfs.VFS) {
	if r != nil {
		r.mu.Lock()
		r.vfs = v
		r.mu.Unlock()
	}
}

// there reports whether name exists, or did a moment ago.
func (r *homeRule) there(name string) bool {
	r.mu.Lock()
	t, ok := r.gone[name]
	v := r.vfs
	r.mu.Unlock()
	if ok && time.Since(t) < goneTime {
		return true
	}
	if v == nil {
		return false
	}
	_, err := v.Stat(name)
	return err == nil
}

// remove notes that name is about to be deleted.
func (r *homeRule) remove(name string) {
	if r == nil {
		return
	}
	name = cleanName(name)
	if isTemporary(name) {
		return
	}
	r.mu.Lock()
	v := r.vfs
	r.mu.Unlock()
	if v != nil {
		if n, err := v.Stat(name); err != nil || n.IsDir() {
			return
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gone == nil {
		r.gone = map[string]time.Time{}
	}
	for n, t := range r.gone {
		if time.Since(t) > goneTime {
			delete(r.gone, n)
		}
	}
	r.gone[name] = time.Now()
}

// create reports whether the file or folder name may be made.
func (r *homeRule) create(name string) bool {
	return r.allows(name) || r.refuse(cleanName(name))
}

// allows is create without telling the user.
func (r *homeRule) allows(name string) bool {
	if r == nil {
		return true
	}
	name = cleanName(name)
	return isTemporary(name) || r.there(name) || !r.inHome(path.Dir(name))
}

// rename reports whether from may become to.
func (r *homeRule) rename(from, to string) bool {
	if r == nil {
		return true
	}
	from, to = cleanName(from), cleanName(to)
	ok := isTemporary(to) || r.there(to) || !r.inHome(path.Dir(to)) ||
		!isTemporary(from) && r.inHome(path.Dir(from)) // it is in the home directory already
	if !ok {
		return r.refuse(to)
	}
	r.remove(from)
	return true
}

func (r *homeRule) refuse(name string) bool {
	if r.refused != nil && !silent.MatchString(path.Base(name)) {
		r.refused(name)
	}
	return false
}

// serverHome finds out which folders of one service are in the home
// directory. It asks the server, so links lead to where the files really are.
type serverHome struct {
	cmd  []string // speaks SFTP on its stdin and stdout
	root string   // the service's folder

	mu         sync.Mutex
	home, base string // real paths of the home directory and of root
	client     *sftp.Client
	stop       func()
	idle       *time.Timer
	known      map[string]homeAnswer
}

type homeAnswer struct {
	in bool
	at time.Time
}

func newServerHome(cmd []string, root string) (*serverHome, error) {
	h := &serverHome{cmd: cmd, root: root, known: map[string]homeAnswer{}}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.open(); err != nil {
		h.shut()
		return nil, err
	}
	return h, nil
}

func (h *serverHome) open() error {
	if h.client != nil {
		return nil
	}
	var err error
	if h.client, h.stop, err = openSFTP(h.cmd); err != nil {
		return err
	}
	if h.home != "" {
		return nil
	}
	home, err := h.client.RealPath(".")
	if err != nil {
		return fmt.Errorf("finding the home directory: %w", err)
	}
	root := h.root
	if root == "" {
		root = "."
	}
	if h.base, err = h.client.RealPath(root); err != nil {
		return fmt.Errorf("finding %s: %w", h.root, err)
	}
	h.home = home
	return nil
}

// openSFTP starts cmd, which speaks SFTP. stop ends it.
func openSFTP(cmd []string) (client *sftp.Client, stop func(), err error) {
	c := exec.Command(cmd[0], append(cmd[1:len(cmd):len(cmd)], "-s", "sftp")...)
	in, err := c.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := c.Start(); err != nil {
		return nil, nil, err
	}
	stop = func() { in.Close(); c.Process.Kill(); c.Wait() }
	if client, err = sftp.NewClientPipe(out, in); err != nil {
		stop()
		return nil, nil, err
	}
	return client, stop, nil
}

func (h *serverHome) shut() {
	if h.idle != nil {
		h.idle.Stop()
	}
	if h.stop != nil {
		h.stop()
	}
	h.client, h.stop = nil, nil
}

func (h *serverHome) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.shut()
}

// contains reports whether the folder dir, relative to the service's folder,
// is in the home directory. Without an answer from the server it goes by the
// name.
func (h *serverHome) contains(dir string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if a, ok := h.known[dir]; ok && time.Since(a.at) < time.Minute {
		return a.in
	}
	p := path.Join(h.base, dir)
	for range 2 { // the connection may have been lost
		if h.open() == nil {
			if real, err := h.client.RealPath(p); err == nil {
				p = real
				break
			}
		}
		h.shut()
	}
	if h.idle != nil {
		h.idle.Stop()
	}
	h.idle = time.AfterFunc(30*time.Second, h.close)
	in := within(p, h.home)
	if len(h.known) > 1000 {
		clear(h.known)
	}
	h.known[dir] = homeAnswer{in, time.Now()}
	return in
}

// within reports whether p is home or below it. An account that is locked
// into one folder sees that as "/", which is not a home directory.
func within(p, home string) bool {
	return home != "/" && (p == home || strings.HasPrefix(p, home+"/"))
}

// newHomeRule makes the rule for a drive with these services.
func newHomeRule(homes map[string]*serverHome, refused func(string)) *homeRule {
	return &homeRule{refused: refused, inHome: func(dir string) bool {
		_, sub, _ := strings.Cut(dir, "/")
		h := homes[serviceIn(homes, dir)]
		return h != nil && h.contains(sub)
	}}
}
