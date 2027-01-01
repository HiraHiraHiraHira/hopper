//go:build windows

package gpu

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"hopper/internal/config"
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeSpaceEx = kernel32.NewProc("GetDiskFreeSpaceExW")
)

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	hideWindow(cmd)
	return cmd
}

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// QueryDisks inspects existing fixed drives relevant to the active configuration (plus C:).
func QueryDisks(cfg config.Config) []DiskInfo {
	seen := map[string]bool{"C:": true}
	addFromPath := func(p string) {
		vol := strings.ToUpper(filepath.VolumeName(p))
		if len(vol) == 2 && vol[1] == ':' {
			seen[vol] = true
		}
	}
	addFromPath(cfg.OutputDir)
	for _, r := range cfg.ModelRoots {
		addFromPath(r.Path)
	}
	for _, r := range cfg.GalleryRoots {
		addFromPath(r.Path)
	}
	for _, d := range []string{"C:", "D:", "E:"} {
		if _, err := os.Stat(d + `\`); err == nil {
			seen[d] = true
		}
	}
	drives := make([]string, 0, len(seen))
	for k := range seen {
		drives = append(drives, k)
	}
	sort.Strings(drives)

	res := make([]DiskInfo, 0, len(drives))
	for _, d := range drives {
		ptr, err := syscall.UTF16PtrFromString(d + `\`)
		if err != nil {
			continue
		}
		var freeBytes, totalBytes, totalFree uint64
		r1, _, _ := procGetDiskFreeSpaceEx.Call(
			uintptr(unsafe.Pointer(ptr)),
			uintptr(unsafe.Pointer(&freeBytes)),
			uintptr(unsafe.Pointer(&totalBytes)),
			uintptr(unsafe.Pointer(&totalFree)),
		)
		if r1 == 0 || totalBytes == 0 {
			continue
		}
		const gib = 1024.0 * 1024.0 * 1024.0
		tot := float64(totalBytes) / gib
		free := float64(freeBytes) / gib
		used := tot - free
		res = append(res, DiskInfo{
			Drive:    d,
			TotalGiB: float64(int(tot*10)) / 10.0,
			UsedGiB:  float64(int(used*10)) / 10.0,
			FreeGiB:  float64(int(free*100)) / 100.0,
			UsedPct:  float64(int((used/tot)*1000)) / 10.0,
		})
	}
	return res
}

func runningImageNames() map[string]bool {
	out, err := hiddenCmd("tasklist", "/FO", "CSV", "/NH").Output()
	m := make(map[string]bool)
	if err != nil {
		return m
	}
	for _, ln := range strings.Split(string(out), "\n") {
		ln = strings.TrimSpace(ln)
		if !strings.HasPrefix(ln, "\"") {
			continue
		}
		end := strings.Index(ln[1:], "\"")
		if end > 0 {
			m[strings.ToLower(ln[1:1+end])] = true
		}
	}
	return m
}

func killPID(pid int) error {
	return hiddenCmd("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).Run()
}

func killImage(name string) error {
	return hiddenCmd("taskkill", "/F", "/T", "/IM", name).Run()
}

func killPortOwner(port int) {
	if port <= 0 {
		return
	}
	out, err := hiddenCmd("netstat", "-ano", "-p", "TCP").Output()
	if err != nil {
		return
	}
	target := fmt.Sprintf(":%d", port)
	myPID := os.Getpid()
	killed := map[int]bool{}
	for _, ln := range strings.Split(string(out), "\n") {
		if !strings.Contains(ln, "LISTENING") {
			continue
		}
		fields := strings.Fields(ln)
		if len(fields) < 5 {
			continue
		}
		if strings.HasSuffix(fields[1], target) {
			pid, err := strconv.Atoi(fields[len(fields)-1])
			if err == nil && pid > 4 && pid != myPID && !killed[pid] {
				killed[pid] = true
				_ = KillPID(pid)
			}
		}
	}
}
