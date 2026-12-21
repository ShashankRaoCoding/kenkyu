package flow

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// ErrNotInstalled means kenryu could not be found.
var ErrNotInstalled = errors.New("Flow needs kenryu installed on this machine: no kenryu command on PATH and python3 cannot import kenryu (pip install kenryu, or set $KENREI_KENRYU to the command that runs it)")

// command is how to run kenryu: the program and the arguments before kenryu's own.
func (r *Runtime) command() ([]string, error) {
	c := r.Command
	if c == "" {
		c = os.Getenv("KENREI_KENRYU")
	}
	if c == "" {
		c = os.Getenv("KENSEN_KENRYU") // its name before the rename to kenrei
	}
	if c != "" {
		f := strings.Fields(c)
		if _, err := exec.LookPath(f[0]); err != nil {
			return nil, fmt.Errorf("kenryu command %q not found", c)
		}
		return f, nil
	}
	if p, err := exec.LookPath("kenryu"); err == nil {
		return []string{p}, nil
	}
	for _, py := range []string{"python3", "python"} {
		if p, err := exec.LookPath(py); err == nil && exec.Command(p, "-c", "import kenryu").Run() == nil {
			return []string{p, "-m", "kenryu"}, nil
		}
	}
	return nil, ErrNotInstalled
}
