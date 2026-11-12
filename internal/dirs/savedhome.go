package dirs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// savedHomeFile is where cali setup keeps the Windows home it found in WSL
// (ADR 0013). It sits in the data dir, which is per machine and never shared.
const savedHomeFile = "windows-home"

// SavedWindowsHome returns the Windows home that cali setup saved in the data
// dir, or "" when none was saved.
func SavedWindowsHome(dataDir string) string {
	b, err := os.ReadFile(filepath.Join(dataDir, savedHomeFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// SaveWindowsHome saves home in the data dir and reports whether that changed
// what was saved.
func SaveWindowsHome(dataDir, home string) (changed bool, err error) {
	if SavedWindowsHome(dataDir) == home {
		return false, nil
	}
	if home == "" || strings.ContainsAny(home, "\r\n") {
		return false, errors.New("windows home: empty or multi-line path")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(filepath.Join(dataDir, savedHomeFile), []byte(home+"\n"), 0o644)
}
