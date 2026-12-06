//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
)

// execReplace runs the target as a child with inherited stdio and exits with
// its exit code. Windows has no exec(2), so this is the closest equivalent.
func execReplace(path string, argv []string, env []string) error {
	cmd := exec.Command(path, argv[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = env
	err := cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		os.Exit(exitErr.ExitCode())
	}
	if err != nil {
		return err
	}
	os.Exit(0)
	return nil
}
