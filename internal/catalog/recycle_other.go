//go:build !windows

package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// moveToRecycleBin moves an already-validated file into the platform trash:
// ~/.Trash on macOS, the freedesktop trash (~/.local/share/Trash) elsewhere.
func moveToRecycleBin(clean string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	var filesDir, infoDir string
	if runtime.GOOS == "darwin" {
		filesDir = filepath.Join(home, ".Trash")
	} else {
		dataHome := os.Getenv("XDG_DATA_HOME")
		if dataHome == "" {
			dataHome = filepath.Join(home, ".local", "share")
		}
		filesDir = filepath.Join(dataHome, "Trash", "files")
		infoDir = filepath.Join(dataHome, "Trash", "info")
	}
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return err
	}
	if infoDir != "" {
		if err := os.MkdirAll(infoDir, 0o755); err != nil {
			return err
		}
	}

	base := filepath.Base(clean)
	dest := filepath.Join(filesDir, base)
	for i := 1; ; i++ {
		if _, err := os.Stat(dest); os.IsNotExist(err) {
			break
		}
		ext := filepath.Ext(base)
		dest = filepath.Join(filesDir, fmt.Sprintf("%s.%d%s", base[:len(base)-len(ext)], i, ext))
	}
	if infoDir != "" {
		info := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
			clean, time.Now().Format("2006-01-02T15:04:05"))
		_ = os.WriteFile(filepath.Join(infoDir, filepath.Base(dest)+".trashinfo"), []byte(info), 0o644)
	}
	if err := os.Rename(clean, dest); err != nil {
		// Cross-device trash: fall back to copy + remove.
		data, rErr := os.ReadFile(clean)
		if rErr != nil {
			return rErr
		}
		if wErr := os.WriteFile(dest, data, 0o644); wErr != nil {
			return wErr
		}
		return os.Remove(clean)
	}
	return nil
}
