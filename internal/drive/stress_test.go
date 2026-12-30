package drive

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/dirkpetersen/drivethru/internal/stress"
)

// stressTime is how long the stress test saves files. DRIVETHRU_STRESS
// changes it, in seconds.
func stressTime() time.Duration {
	if n, err := strconv.Atoi(os.Getenv("DRIVETHRU_STRESS")); err == nil {
		return time.Duration(n) * time.Second
	}
	return 12 * time.Second
}

func TestStressChild(t *testing.T) {
	child, err := stress.Child()
	if err != nil {
		t.Fatal(err)
	}
	if !child {
		t.Skip("only for TestStress")
	}
}

// stressDrive saves files in the service folder drive of m and compares them
// with server, where they are stored.
func stressDrive(t *testing.T, drive, server string, wait func()) {
	seed := uint64(time.Now().UnixNano())
	if n, err := strconv.ParseUint(os.Getenv("DRIVETHRU_SEED"), 10, 64); err == nil {
		seed = n
	}
	res, err := stress.InChild("TestStressChild", drive, seed, stressTime())
	if err != nil {
		t.Fatal(err)
	}
	wait()
	var list []string
	filepath.WalkDir(server, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			n, _ := filepath.Rel(server, p)
			list = append(list, filepath.ToSlash(n))
		}
		return nil
	})
	for _, w := range res.Check(list, func(n string) ([]byte, error) { return os.ReadFile(filepath.Join(server, n)) }) {
		t.Error(w)
	}
	t.Logf("seed %d: %d files saved, %d errors for the programs", seed, res.Steps, res.Errors)
	if res.Steps < 20 {
		t.Error("hardly anything was saved")
	}
}
