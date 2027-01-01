//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

const errorAlreadyExists syscall.Errno = 183

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW = kernel32.NewProc("CreateMutexW")
	procCloseHandle  = kernel32.NewProc("CloseHandle")
)

// acquireSingleInstanceMutex claims the single-instance named mutex. It returns
// a release func and whether this process is the primary instance.
func acquireSingleInstanceMutex() (func(), bool) {
	namePtr, err := syscall.UTF16PtrFromString(`Local\HopperStudioSingleInstance`)
	if err != nil {
		return func() {}, true
	}
	h, _, callErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if h == 0 {
		return func() {}, true
	}
	if callErr == errorAlreadyExists {
		_, _, _ = procCloseHandle.Call(h)
		return func() {}, false
	}
	return func() {
		_, _, _ = procCloseHandle.Call(h)
	}, true
}
