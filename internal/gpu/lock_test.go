//go:build windows

package gpu

import (
	"context"
	"fmt"
	"runtime"
	"testing"
	"time"
)

func TestAcquireNamedMutexMutualExclusionAcrossOSThreads(t *testing.T) {
	name := fmt.Sprintf(`Local\HopperTestGPULock_%d`, time.Now().UnixNano())

	acquired1 := make(chan struct{})
	release1 := make(chan struct{})
	done1 := make(chan error, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		unlock, err := acquireNamedMutex(context.Background(), name)
		if err != nil {
			done1 <- err
			return
		}
		close(acquired1)
		<-release1
		unlock()
		done1 <- nil
	}()

	<-acquired1

	// Second OS thread with short timeout must be blocked while first holds the mutex.
	blockedErrCh := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
		defer cancel()
		unlock, err := acquireNamedMutex(ctx, name)
		if err == nil {
			unlock()
		}
		blockedErrCh <- err
	}()

	if err := <-blockedErrCh; err == nil {
		t.Fatalf("expected second OS thread to time out while mutex is held")
	}

	// Release first holder and verify second thread can now acquire immediately.
	close(release1)
	if err := <-done1; err != nil {
		t.Fatalf("holder 1 error: %v", err)
	}

	okCh := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		unlock, err := acquireNamedMutex(ctx, name)
		if err == nil {
			unlock()
		}
		okCh <- err
	}()

	if err := <-okCh; err != nil {
		t.Fatalf("expected acquisition after release to succeed, got: %v", err)
	}
}
