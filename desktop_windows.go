//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
)

// pickMediaFile shows the native Windows open-file dialog via PowerShell.
func pickMediaFile(filter string) (string, error) {
	ps := fmt.Sprintf(`Add-Type -AssemblyName System.Windows.Forms; $d = New-Object System.Windows.Forms.OpenFileDialog; $d.Filter = '%s'; if ($d.ShowDialog() -eq 'OK') { Write-Output $d.FileName }`, filter)
	cmd := exec.Command("powershell", "-NoProfile", "-STA", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// pickAssetFiles shows a multi-select native Windows open-file dialog for models, LoRAs, and workflows.
func pickAssetFiles(filter string) ([]string, error) {
	ps := fmt.Sprintf(`Add-Type -AssemblyName System.Windows.Forms; $d = New-Object System.Windows.Forms.OpenFileDialog; $d.Multiselect = $true; $d.Filter = '%s'; if ($d.ShowDialog() -eq 'OK') { $d.FileNames | ForEach-Object { Write-Output $_ } }`, filter)
	cmd := exec.Command("powershell", "-NoProfile", "-STA", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, line := range strings.Split(string(out), "\n") {
		if s := strings.TrimSpace(line); s != "" {
			paths = append(paths, s)
		}
	}
	return paths, nil
}

func openPath(rawPath string) error {
	cmd := exec.Command("cmd.exe", "/c", "start", "", rawPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

func revealInExplorer(rawPath string) error {
	cmd := exec.Command("explorer.exe", "/select,", rawPath)
	return cmd.Start()
}

func openURL(rawURL string) error {
	cmd := exec.Command("cmd.exe", "/c", "start", "", rawURL)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}
