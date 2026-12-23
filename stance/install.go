package stance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// source is the tenbin this kenrei installs: one fixed version, so that an
// update to tenbin reaches people only with a kenrei that was tested with it.
const source = "https://github.com/ShashankRaoCoding/tenbin/archive/143b41303a547c7451d169e00d413a13d4f1d718d6b09fcceabee18d3b5bf71c.zip"

var errNotInstalled = errors.New("tenbin is not installed")

// command is how to run tenbin.
func (r *Runtime) command() ([]string, error) {
	c := r.Command
	if c == "" {
		c = os.Getenv("KENREI_TENBIN")
	}
	if c != "" {
		f := strings.Fields(c)
		if len(f) == 0 {
			return nil, errNotInstalled
		}
		if _, err := exec.LookPath(f[0]); err != nil {
			return nil, fmt.Errorf("tenbin command %q not found", c)
		}
		return f, nil
	}
	if r.installed() {
		return []string{r.script("tenbin")}, nil
	}
	if p, err := exec.LookPath("tenbin"); err == nil {
		return []string{p}, nil
	}
	return nil, errNotInstalled
}

func (r *Runtime) venv() string { return filepath.Join(r.Home, "venv") }

// script is a program in the environment kenrei made.
func (r *Runtime) script(name string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(r.venv(), "Scripts", name+".exe")
	}
	return filepath.Join(r.venv(), "bin", name)
}

// The version file is written last, so half an install does not count, and
// neither does the tenbin of an older kenrei.
func (r *Runtime) versionFile() string { return filepath.Join(r.Home, "version") }

func (r *Runtime) installed() bool {
	v, err := os.ReadFile(r.versionFile())
	return err == nil && string(v) == source
}

// install makes a Python environment of tenbin's own and installs it there,
// which leaves the user's Python packages alone.
func (r *Runtime) install(ctx context.Context) error {
	python, err := findPython(ctx)
	if err != nil {
		return err
	}
	os.Remove(r.versionFile())
	if err := os.RemoveAll(r.venv()); err != nil {
		return fmt.Errorf("clearing the old install: %w", err)
	}
	if err := os.MkdirAll(r.Home, 0o755); err != nil {
		return err
	}
	if err := r.run(ctx, python, "-m", "venv", r.venv()); err != nil {
		return fmt.Errorf("making a Python environment: %w", err)
	}
	if err := r.run(ctx, r.script("python"), "-m", "pip", "install", "--disable-pip-version-check", source); err != nil {
		return fmt.Errorf("installing tenbin: %w", err)
	}
	return os.WriteFile(r.versionFile(), []byte(source), 0o644)
}

// run runs a command, and explains a failure with the end of its output.
func (r *Runtime) run(ctx context.Context, name string, args ...string) error {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err == nil {
		return nil
	}
	r.logf("%s %s:\n%s", name, strings.Join(args, " "), out)
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > 4 {
		lines = lines[len(lines)-4:]
	}
	return fmt.Errorf("%w\n%s", err, strings.Join(lines, "\n"))
}

// findPython finds a Python new enough for tenbin.
func findPython(ctx context.Context) (string, error) {
	const check = "import sys; sys.exit(sys.version_info < (3, 11))"
	for _, name := range []string{"python3", "python", "py"} {
		p, err := exec.LookPath(name)
		if err == nil && exec.CommandContext(ctx, p, "-c", check).Run() == nil {
			return p, nil
		}
	}
	return "", errors.New("tenbin needs Python 3.11 or later, and kenrei could not find one. Install it from python.org, then try again")
}

// The declined file remembers that the user does not want tenbin.
func (r *Runtime) declinedFile() string { return filepath.Join(r.Home, "declined") }

func (r *Runtime) declined() bool {
	_, err := os.Stat(r.declinedFile())
	return err == nil
}

func (r *Runtime) decline() {
	if os.MkdirAll(r.Home, 0o755) == nil {
		os.WriteFile(r.declinedFile(), nil, 0o644) // if this fails, kenrei asks again
	}
}
