package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Interpreter is the Python the launcher hands to kensen and kenryu.
type Interpreter struct {
	Path   string // absolute path to the python executable
	Source string // "env", "venv", "system" (for diagnostics)
}

// ResolveInterpreter picks the interpreter to pass to the tools.
//
// Precedence:
//  1. $KENKYU_PYTHON            explicit override, used as-is
//  2. bundled interpreter       run through a per-user venv so installed
//     packages survive upgrades of the bundle
//  3. python3/python on PATH    fallback so a bare `go build` still works
//
// An explicit --interpreter flag on the command line is handled by the
// caller and never reaches this function.
func ResolveInterpreter(l Layout) (Interpreter, error) {
	if p := os.Getenv("KENKYU_PYTHON"); p != "" {
		abs, err := exec.LookPath(p)
		if err != nil {
			return Interpreter{}, fmt.Errorf("KENKYU_PYTHON=%q: %w", p, err)
		}
		return Interpreter{Path: abs, Source: "env"}, nil
	}

	if base := l.BundledPython(); base != "" {
		venvPy, err := ensureVenv(l, base)
		if err != nil {
			return Interpreter{}, err
		}
		return Interpreter{Path: venvPy, Source: "venv"}, nil
	}

	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil {
			return Interpreter{Path: p, Source: "system"}, nil
		}
	}
	return Interpreter{}, errors.New(
		"no Python interpreter found: the bundle has no python/ folder, " +
			"KENKYU_PYTHON is unset and there is no python on PATH")
}

// ensureVenv makes sure <data>/venv exists and was built from the current
// bundled interpreter. If the bundled Python changed (different version),
// the old venv is moved aside to venv.old rather than deleted, because it
// holds the user's installed packages.
func ensureVenv(l Layout, basePython string) (string, error) {
	version, err := pythonVersion(basePython)
	if err != nil {
		return "", fmt.Errorf("bundled interpreter %s is not runnable: %w", basePython, err)
	}

	venvPy := l.VenvPython()
	stampPath := filepath.Join(l.VenvDir, ".kenkyu-python")

	if isFile(venvPy) {
		if stamp, err := os.ReadFile(stampPath); err == nil && strings.TrimSpace(string(stamp)) == version {
			return venvPy, nil
		}
		old := l.VenvDir + ".old"
		_ = os.RemoveAll(old)
		if err := os.Rename(l.VenvDir, old); err != nil {
			return "", fmt.Errorf("cannot move outdated venv aside: %w", err)
		}
		fmt.Fprintf(os.Stderr, "kenkyu: bundled Python changed to %s; old packages kept in %s\n", version, old)
	}

	if err := os.MkdirAll(l.DataDir, 0o755); err != nil {
		return "", err
	}
	fmt.Fprintf(os.Stderr, "kenkyu: creating Python environment in %s ...\n", l.VenvDir)
	cmd := exec.Command(basePython, "-m", "venv", l.VenvDir)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("creating venv failed: %w", err)
	}
	if !isFile(venvPy) {
		return "", fmt.Errorf("venv created but %s is missing", venvPy)
	}
	if err := os.WriteFile(stampPath, []byte(version+"\n"), 0o644); err != nil {
		return "", err
	}
	return venvPy, nil
}

// pythonVersion returns a string like "3.12.7" for the given interpreter.
func pythonVersion(py string) (string, error) {
	out, err := exec.Command(py, "-c",
		"import sys; print('.'.join(map(str, sys.version_info[:3])))").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
