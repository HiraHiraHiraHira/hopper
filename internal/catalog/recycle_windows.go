//go:build windows

package catalog

import (
	"fmt"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	shell32             = syscall.NewLazyDLL("shell32.dll")
	procSHFileOperation = shell32.NewProc("SHFileOperationW")
)

type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

// moveToRecycleBin sends an already-validated file to the Windows Recycle Bin.
func moveToRecycleBin(clean string) error {
	u16 := utf16.Encode([]rune(clean))
	u16 = append(u16, 0, 0)
	op := shFileOpStructW{
		wFunc:  3,
		pFrom:  &u16[0],
		fFlags: 0x0040 | 0x0010 | 0x0004,
	}
	ret, _, _ := procSHFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	if ret != 0 || op.fAnyOperationsAborted != 0 {
		return fmt.Errorf("无法移入回收站 (code=%d)", ret)
	}
	return nil
}
