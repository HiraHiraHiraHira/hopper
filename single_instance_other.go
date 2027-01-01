//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
)

// acquireSingleInstanceMutex claims an exclusive flock on a temp file. It
// returns a release func and whether this process is the primary instance.
// The kernel releases the lock automatically if the process dies.
func acquireSingleInstanceMutex() (func(), bool) {
	lockPath := filepath.Join(os.TempDir(), "hopper-studio-single-instance.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return func() {}, true
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return func() {}, false
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, true
}
