// Package stress saves files on a drive in all the ways that programs do,
// many at once and while others open the same files. Only tests use it.
package stress

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Result is what must be on the server when all uploads are done.
type Result struct {
	Files  map[string][]byte // by name, with slashes, below the folder
	Steps  int
	Errors int // that a program got; the old content must then still be there
	Wrong  []string
}

type worker struct {
	folders bool   // rename the folder too
	dir     string // below root
	root    string
	r       *rand.Rand
	files   map[string][]byte
	res     *Result
	mu      *sync.Mutex
}

// InChild runs Run in another process, this test program with the test
// function name, which must call Child. A process that uses a FUSE drive which
// it serves itself can freeze, because Go's epoll calls wait for the drive.
func InChild(test, root string, seed uint64, d time.Duration) (*Result, error) {
	out, err := os.CreateTemp("", "stress")
	if err != nil {
		return nil, err
	}
	out.Close()
	defer os.Remove(out.Name())
	cmd := exec.Command(os.Args[0], "-test.run=^"+test+"$")
	cmd.Env = append(os.Environ(), "STRESS_ROOT="+root, "STRESS_OUT="+out.Name(), fmt.Sprintf("STRESS_SEED=%d", seed), "STRESS_TIME="+d.String())
	if b, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, b)
	}
	b, err := os.ReadFile(out.Name())
	if err != nil {
		return nil, err
	}
	res := &Result{}
	return res, json.Unmarshal(b, res)
}

// Child does the work of InChild. It reports false when this is not a child.
func Child() (bool, error) {
	root := os.Getenv("STRESS_ROOT")
	if root == "" {
		return false, nil
	}
	seed, err := strconv.ParseUint(os.Getenv("STRESS_SEED"), 10, 64)
	if err != nil {
		return true, err
	}
	d, err := time.ParseDuration(os.Getenv("STRESS_TIME"))
	if err != nil {
		return true, err
	}
	b, err := json.Marshal(Run(root, seed, d))
	if err != nil {
		return true, err
	}
	return true, os.WriteFile(os.Getenv("STRESS_OUT"), b, 0o600)
}

// still is how many of the four programs never rename their folder.
const still = 2

// leftOver reports whether the file is what macOS makes of a file on NFS that
// is deleted while it is open. It removes the file when the last program
// closes it, but by its path, which fails after the folder was renamed.
func leftOver(name string) bool {
	dir, file, _ := strings.Cut(name, "/")
	return strings.HasPrefix(file, ".nfs.") && dir >= fmt.Sprintf("w%d", still)
}

// Run works in the empty folder root for d.
func Run(root string, seed uint64, d time.Duration) *Result {
	res := &Result{Files: map[string][]byte{}}
	var mu sync.Mutex
	var wg, noise sync.WaitGroup
	var stop atomic.Bool
	end := time.Now().Add(d)
	for i := range 4 {
		w := &worker{
			folders: i >= still, dir: fmt.Sprintf("w%d", i), root: root, r: rand.New(rand.NewPCG(seed, uint64(i))),
			files: map[string][]byte{}, res: res, mu: &mu,
		}
		if err := os.Mkdir(filepath.Join(root, w.dir), 0o777); err != nil {
			res.Wrong = append(res.Wrong, err.Error())
			return res
		}
		wg.Go(func() {
			for time.Now().Before(end) {
				w.step()
			}
			mu.Lock()
			defer mu.Unlock()
			for n, b := range w.files {
				res.Files[w.dir+"/"+n] = b
			}
		})
	}
	for i := range 3 { // virus scanners, previews, search
		r := rand.New(rand.NewPCG(seed, uint64(100+i)))
		noise.Go(func() {
			b := make([]byte, 100000)
			for !stop.Load() {
				f, err := os.Open(filepath.Join(root, fmt.Sprintf("w%d", r.IntN(4)), name(r)))
				if err != nil {
					time.Sleep(time.Millisecond)
					continue
				}
				if r.IntN(3) > 0 {
					f.ReadAt(b[:1+r.IntN(len(b)-1)], int64(r.IntN(50000)))
				}
				time.Sleep(time.Duration(r.IntN(30)) * time.Millisecond)
				f.Close()
			}
		})
	}
	wg.Wait()
	stop.Store(true)
	noise.Wait()
	return res
}

func name(r *rand.Rand) string { return fmt.Sprintf("f%d.dat", r.IntN(5)) }

func (w *worker) content() []byte {
	b := make([]byte, w.r.IntN(1<<w.r.IntN(21))+1)
	for i := range b {
		b[i] = byte(w.r.Uint32()) | 1 // never zero
	}
	copy(b, "text") // does not look encrypted
	return b
}

// retry tries for a while: on Windows a file that is open is locked.
func retry(do func() error) (err error) {
	for range 100 {
		if err = do(); err == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return err
}

func write(file string, flags int, at int64, b []byte) error {
	f, err := os.OpenFile(file, flags, 0o666)
	if err != nil {
		return err
	}
	for len(b) > 0 && err == nil {
		n := min(len(b), 60000)
		if flags&os.O_APPEND != 0 {
			_, err = f.Write(b[:n])
		} else {
			_, err = f.WriteAt(b[:n], at)
		}
		at, b = at+int64(n), b[n:]
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (w *worker) step() {
	n := name(w.r)
	file := filepath.Join(w.root, w.dir, n)
	old, there := w.files[n]
	now := w.content()
	var how string
	var err error
	failed := func(what string, err error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.res.Errors++
		if len(w.res.Wrong) < 20 && !there {
			w.res.Wrong = append(w.res.Wrong, fmt.Sprintf("%s/%s %s: %v", w.dir, n, what, err))
		}
	}
	ops := 8
	if !w.folders {
		ops = 7
	}
	op := w.r.IntN(ops)
	if !there {
		op = 0
	}
	switch op {
	case 0:
		how = "write"
		err = retry(func() error { return write(file, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0, now) })
		if err != nil && there { // it may be cut now
			now = nil
			delete(w.files, n)
			retry(func() error { return os.Remove(file) })
			failed(how, err)
			return
		}
	case 1, 2:
		how = "replace"
		tmp := file + ".tmp"
		if err = retry(func() error { return write(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0, now) }); err == nil {
			if err = retry(func() error { return os.Rename(tmp, file) }); err != nil {
				retry(func() error { return os.Remove(tmp) })
			}
		}
	case 3:
		how = "swap"
		tmp, aside := file+".tmp", file+".old"
		if err = retry(func() error { return write(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0, now) }); err != nil {
			break
		}
		if err = retry(func() error { return os.Rename(file, aside) }); err != nil {
			retry(func() error { return os.Remove(tmp) })
			break
		}
		if err = retry(func() error { return os.Rename(tmp, file) }); err != nil {
			retry(func() error { return os.Rename(aside, file) })
			retry(func() error { return os.Remove(tmp) })
			break
		}
		if e := retry(func() error { return os.Remove(aside) }); e != nil {
			w.files[n+".old"] = old
		}
	case 4:
		how = "delete and write"
		if err = retry(func() error { return os.Remove(file) }); err == nil {
			err = retry(func() error { return write(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0, now) })
			if err != nil {
				delete(w.files, n)
				retry(func() error { return os.Remove(file) })
				failed(how, err)
				return
			}
		}
	case 5:
		how = "append"
		if len(old) > 4<<20 {
			return
		}
		if err = retry(func() error { return write(file, os.O_WRONLY|os.O_APPEND, 0, now) }); err == nil {
			now = append(bytes.Clone(old), now...)
		}
	case 6:
		how = "write in place"
		at := w.r.IntN(len(old) + 1)
		if err = retry(func() error { return write(file, os.O_RDWR, int64(at), now) }); err == nil {
			b := bytes.Clone(old)
			if need := at + len(now); need > len(b) {
				b = append(b, make([]byte, need-len(b))...)
			}
			copy(b[at:], now)
			now = b
		}
	case 7:
		how = "rename the folder"
		other := filepath.Join(w.root, w.dir+"-other")
		err = retry(func() error { return os.Rename(filepath.Join(w.root, w.dir), other) })
		if err == nil {
			err = retry(func() error { return os.Rename(other, filepath.Join(w.root, w.dir)) })
		}
		now = old
	}
	if err != nil {
		failed(how, err)
		now = old
	}
	w.files[n] = now
	w.mu.Lock()
	w.res.Steps++
	w.mu.Unlock()
	var got []byte
	err = retry(func() error {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		got, err = io.ReadAll(f)
		return err
	})
	if err != nil || !bytes.Equal(got, now) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if len(w.res.Wrong) < 20 {
			w.res.Wrong = append(w.res.Wrong, fmt.Sprintf("%s/%s after %q: %s, %v", w.dir, n, how, Differ(got, now), err))
		}
	}
}

// Differ says where got is not want.
func Differ(got, want []byte) string {
	at := 0
	for at < len(got) && at < len(want) && got[at] == want[at] {
		at++
	}
	return fmt.Sprintf("%d bytes, want %d, different from byte %d", len(got), len(want), at)
}

// Check compares the folder root on the server, read with read, with r.
func (r *Result) Check(list []string, read func(name string) ([]byte, error)) (wrong []string) {
	wrong = append(wrong, r.Wrong...)
	seen := map[string]bool{}
	for _, n := range list {
		seen[n] = true
		if leftOver(n) {
			continue
		}
		want, ok := r.Files[n]
		if !ok {
			wrong = append(wrong, n+" is on the server, but must not be")
			continue
		}
		if got, err := read(n); err != nil || !bytes.Equal(got, want) {
			wrong = append(wrong, fmt.Sprintf("%s on the server: %s, %v", n, Differ(got, want), err))
		}
	}
	for n := range r.Files {
		if !seen[n] {
			wrong = append(wrong, n+" is not on the server")
		}
	}
	return wrong
}
