package cli

import (
	"os"
	"path/filepath"
	"runtime"
)

// defaultDB is the library to open when --db is not given.
func defaultDB() string {
	if p := getenv("KENREI_DB", "KENSEN_DB"); p != "" {
		return p
	}
	return existingOr("kenrei.db", "kensen.db", "kenkyu.db")
}

// getenv returns the first of the named variables that is set. kenrei was
// called kensen, so the old KENSEN_ names are read after the new ones.
func getenv(names ...string) string {
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			return v
		}
	}
	return ""
}

// existingOr returns path unless it is missing and one of the paths it
// replaced (from before the rename to kenrei) exists, so an existing library
// or nodes folder keeps being used.
func existingOr(path string, old ...string) string {
	if _, err := os.Stat(path); err == nil {
		return path
	}
	for _, o := range old {
		if _, err := os.Stat(o); err == nil {
			return o
		}
	}
	return path
}

// dataDir is where kenrei keeps what it installs, the same folder that the
// Python launcher (python/src/kenrei/_launcher.py) keeps the binary in.
func dataDir() string {
	if h := getenv("KENREI_HOME", "KENSEN_HOME"); h != "" {
		return h
	}
	home, _ := os.UserHomeDir()
	var root string
	switch runtime.GOOS {
	case "windows":
		if root = os.Getenv("LOCALAPPDATA"); root == "" {
			root = filepath.Join(home, "AppData", "Local")
		}
	case "darwin":
		root = filepath.Join(home, "Library", "Application Support")
	default:
		if root = os.Getenv("XDG_DATA_HOME"); root == "" {
			root = filepath.Join(home, ".local", "share")
		}
	}
	return filepath.Join(root, "kenrei")
}
