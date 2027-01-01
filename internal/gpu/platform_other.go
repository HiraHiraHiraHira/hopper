//go:build !windows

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

	"hopper/internal/config"
)

func hiddenCmd(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

// hideWindow is a no-op outside Windows: there is no console window to hide.
func hideWindow(cmd *exec.Cmd) {}

// QueryDisks reports the filesystems holding the configured output/model/gallery
// roots (plus /), via statfs.
func QueryDisks(cfg config.Config) []DiskInfo {
	paths := []string{"/", cfg.OutputDir}
	for _, r := range cfg.ModelRoots {
		paths = append(paths, r.Path)
	}
	for _, r := range cfg.GalleryRoots {
		paths = append(paths, r.Path)
	}
	seen := map[string]bool{}
	res := make([]DiskInfo, 0, len(paths))
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		// Walk up to the nearest existing ancestor so not-yet-created
		// output directories still report their filesystem.
		dir := p
		for {
			if _, err := os.Stat(dir); err == nil {
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				dir = ""
				break
			}
			dir = parent
		}
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		var st syscall.Statfs_t
		if err := syscall.Statfs(dir, &st); err != nil {
			continue
		}
		totalBytes := uint64(st.Blocks) * uint64(st.Bsize)
		freeBytes := uint64(st.Bavail) * uint64(st.Bsize)
		if totalBytes == 0 {
			continue
		}
		const gib = 1024.0 * 1024.0 * 1024.0
		tot := float64(totalBytes) / gib
		free := float64(freeBytes) / gib
		used := tot - free
		res = append(res, DiskInfo{
			Drive:    dir,
			TotalGiB: float64(int(tot*10)) / 10.0,
			UsedGiB:  float64(int(used*10)) / 10.0,
			FreeGiB:  float64(int(free*100)) / 100.0,
			UsedPct:  float64(int((used/tot)*1000)) / 10.0,
		})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Drive < res[j].Drive })
	return res
}

func runningImageNames() map[string]bool {
	out, err := hiddenCmd("ps", "-axo", "comm=").Output()
	m := make(map[string]bool)
	if err != nil {
		return m
	}
	for _, ln := range strings.Split(string(out), "\n") {
		name := strings.ToLower(filepath.Base(strings.TrimSpace(ln)))
		if name != "" {
			m[name] = true
		}
	}
	return m
}

func killPID(pid int) error {
	// Mirror taskkill /T: take down the whole process group when the target
	// leads its own group (and that group is not ours), else just the pid.
	if pgid, err := syscall.Getpgid(pid); err == nil && pgid == pid && pgid != syscall.Getpgrp() {
		if err := syscall.Kill(-pid, syscall.SIGKILL); err == nil {
			return nil
		}
	}
	return syscall.Kill(pid, syscall.SIGKILL)
}

func killImage(name string) error {
	// MatchNames are configured as Windows image names (e.g. "python.exe");
	// strip the suffix so pkill can match the Unix process name.
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(name)), ".exe")
	if base == "" {
		return fmt.Errorf("invalid image name %q", name)
	}
	return hiddenCmd("pkill", "-9", "-x", base).Run()
}

func killPortOwner(port int) {
	if port <= 0 {
		return
	}
	out, err := hiddenCmd("lsof", "-ti", fmt.Sprintf("tcp:%d", port), "-sTCP:LISTEN").Output()
	if err != nil {
		return
	}
	myPID := os.Getpid()
	killed := map[int]bool{}
	for _, ln := range strings.Split(string(out), "\n") {
		pid, err := strconv.Atoi(strings.TrimSpace(ln))
		if err == nil && pid > 4 && pid != myPID && !killed[pid] {
			killed[pid] = true
			_ = KillPID(pid)
		}
	}
}
