//go:build windows

package gpu

import (
	"context"
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

const (
	gpuMutexName  = `Local\HopperGPUExecutionMutex`
	waitObject0   = 0x00000000
	waitAbandoned = 0x00000080
	waitTimeout   = 0x00000102
)

var (
	procCreateMutexW        = kernel32.NewProc("CreateMutexW")
	procWaitForSingleObject = kernel32.NewProc("WaitForSingleObject")
	procReleaseMutex        = kernel32.NewProc("ReleaseMutex")
	procCloseHandle         = kernel32.NewProc("CloseHandle")
)

// AcquireGPULock acquires a Windows named mutex shared across Hopper GUI, CLI, and MCP
// processes so concurrent runs never collide on a single GPU's VRAM.
// If the previous holder crashed, Windows automatically yields WAIT_ABANDONED cleanly.
func AcquireGPULock(ctx context.Context) (func(), error) {
	return acquireNamedMutex(ctx, gpuMutexName)
}

func acquireNamedMutex(ctx context.Context, name string) (func(), error) {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, _, callErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if h == 0 {
		return nil, fmt.Errorf("CreateMutexW(%s) failed: %v", name, callErr)
	}

	for {
		ret, _, wErr := procWaitForSingleObject.Call(h, 250)
		switch ret {
		case waitObject0, waitAbandoned:
			var once sync.Once
			return func() {
				once.Do(func() {
					_, _, _ = procReleaseMutex.Call(h)
					_, _, _ = procCloseHandle.Call(h)
				})
			}, nil
		case waitTimeout:
			if ctx != nil && ctx.Err() != nil {
				_, _, _ = procCloseHandle.Call(h)
				return nil, ctx.Err()
			}
		default:
			_, _, _ = procCloseHandle.Call(h)
			return nil, fmt.Errorf("WaitForSingleObject(%s) failed: ret=0x%x err=%v", name, ret, wErr)
		}
	}
}
