//go:build !windows

package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// pickMediaFile uses zenity/kdialog when available; the filter argument is a
// Windows dialog filter string and is ignored on other platforms.
func pickMediaFile(filter string) (string, error) {
	for _, args := range [][]string{
		{"zenity", "--file-selection"},
		{"kdialog", "--getopenfilename"},
	} {
		path, err := exec.LookPath(args[0])
		if err != nil {
			continue
		}
		out, err := exec.Command(path, args[1:]...).Output()
		if err != nil {
			// User cancelled the dialog.
			return "", nil
		}
		return strings.TrimSpace(string(out)), nil
	}
	return "", fmt.Errorf("当前平台未找到文件选择器（zenity/kdialog），请拖放文件到窗口")
}

func pickAssetFiles(filter string) ([]string, error) {
	if path, err := exec.LookPath("zenity"); err == nil {
		out, err := exec.Command(path, "--file-selection", "--multiple", "--separator=\n").Output()
		if err != nil {
			return nil, nil
		}
		var paths []string
		for _, line := range strings.Split(string(out), "\n") {
			if s := strings.TrimSpace(line); s != "" {
				paths = append(paths, s)
			}
		}
		return paths, nil
	}
	p, err := pickMediaFile(filter)
	if err != nil || p == "" {
		return nil, err
	}
	return []string{p}, nil
}

func openerCmd() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}

func openPath(rawPath string) error {
	return exec.Command(openerCmd(), rawPath).Start()
}

func revealInExplorer(rawPath string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", "-R", rawPath).Start()
	}
	return exec.Command(openerCmd(), filepath.Dir(rawPath)).Start()
}

func openURL(rawURL string) error {
	return exec.Command(openerCmd(), rawURL).Start()
}
