package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// Layout describes where the launcher expects to find its parts.
//
// An installed bundle looks like this:
//
//	<root>/
//	  kenkyu(.exe)          the launcher (this program)
//	  python/               relocatable CPython (python-build-standalone)
//
// The plugins (kensen, kenryu) are not part of the bundle. `kenkyu setup`
// pip-installs them into a per-user venv, which lives outside the install
// folder so upgrading kenkyu never wipes it.
type Layout struct {
	Root       string // install root
	PythonHome string // <root>/python
	DataDir    string // per-user writable directory
	VenvDir    string // <DataDir>/venv
}

// exeName appends ".exe" on Windows.
func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// ResolveLayout works out the install root and data directory.
//
// Root precedence: $KENKYU_HOME, then the directory containing the launcher
// executable (symlinks resolved, so a symlink on PATH still finds the bundle).
// Data precedence: $KENKYU_DATA, then the OS per-user data directory.
func ResolveLayout() (Layout, error) {
	root := os.Getenv("KENKYU_HOME")
	if root == "" {
		exe, err := os.Executable()
		if err != nil {
			return Layout{}, err
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		root = filepath.Dir(exe)
	}

	data := os.Getenv("KENKYU_DATA")
	if data == "" {
		d, err := userDataDir()
		if err != nil {
			return Layout{}, err
		}
		data = filepath.Join(d, "kenkyu")
	}

	return Layout{
		Root:       root,
		PythonHome: filepath.Join(root, "python"),
		DataDir:    data,
		VenvDir:    filepath.Join(data, "venv"),
	}, nil
}

// userDataDir returns the OS-appropriate per-user data directory.
func userDataDir() (string, error) {
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("LocalAppData"); d != "" {
			return d, nil
		}
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Application Support"), nil
	default:
		if d := os.Getenv("XDG_DATA_HOME"); d != "" {
			return d, nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".local", "share"), nil
	}
	return "", errors.New("cannot determine a per-user data directory")
}

// ToolPath returns where pip puts a plugin's executable (kensen, kenryu) for
// the given interpreter: the interpreter's own directory, which is bin/ in a
// Unix venv and Scripts\ in a Windows one.
func ToolPath(python, name string) string {
	return filepath.Join(filepath.Dir(python), exeName(name))
}

// BundledPython returns the interpreter inside the bundle, or "" if absent.
func (l Layout) BundledPython() string {
	var candidates []string
	if runtime.GOOS == "windows" {
		candidates = []string{filepath.Join(l.PythonHome, "python.exe")}
	} else {
		candidates = []string{
			filepath.Join(l.PythonHome, "bin", "python3"),
			filepath.Join(l.PythonHome, "bin", "python"),
		}
	}
	for _, c := range candidates {
		if isFile(c) {
			return c
		}
	}
	return ""
}

// VenvPython returns the venv's interpreter path (it may not exist yet).
func (l Layout) VenvPython() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(l.VenvDir, "Scripts", "python.exe")
	}
	return filepath.Join(l.VenvDir, "bin", "python")
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}
