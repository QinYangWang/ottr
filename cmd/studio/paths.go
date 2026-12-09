package main

import (
	"os"
	"path/filepath"
)

// defaultRecordingsDir chooses the default folder for recordings:
//   - If the legacy userData/recordings folder already contains files, keep
//     using it so existing installs do not lose sight of prior recordings.
//   - Otherwise prefer <Videos>/Ottr (~/Movies/Ottr on macOS,
//     %USERPROFILE%\Videos\Ottr on Windows) so recordings live in a visible
//     media folder instead of hidden application data.
//   - Falls back to userData/recordings if videosDir is unavailable.
func defaultRecordingsDir(userDataDir, videosDir string) string {
	legacy := filepath.Join(userDataDir, "recordings")
	if dirHasEntries(legacy) {
		return legacy
	}
	if videosDir != "" {
		return filepath.Join(videosDir, "Ottr")
	}
	return legacy
}

// defaultModelsDir chooses the default folder for downloaded models:
//   - On Windows, prefer <LocalAppData>/Ottr/<subDir> (cacheDir) over Roaming
//     AppData so multi-gigabyte models are not placed in the roaming profile,
//     unless the legacy userData/<subDir> folder already holds files.
//   - On macOS and Linux, keep userData/<subDir> so models persist across OS
//     cache cleanups.
func defaultModelsDir(goos, userDataDir, cacheDir, subDir string) string {
	legacy := filepath.Join(userDataDir, subDir)
	if goos != "windows" || cacheDir == "" || dirHasEntries(legacy) {
		return legacy
	}
	return filepath.Join(cacheDir, subDir)
}

func dirHasEntries(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && len(entries) > 0
}
