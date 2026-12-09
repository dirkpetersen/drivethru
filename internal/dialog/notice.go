package dialog

import (
	"os/exec"
	"sync"
)

// startNotice starts cmd and returns a function that ends it (once).
func startNotice(cmd *exec.Cmd) func() {
	if err := cmd.Start(); err != nil {
		return func() {}
	}
	go cmd.Wait()
	var once sync.Once
	return func() { once.Do(func() { cmd.Process.Kill() }) }
}
