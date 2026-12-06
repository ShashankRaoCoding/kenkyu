//go:build !windows

package main

import "syscall"

// execReplace replaces the launcher process with the target, so terminal
// handling, signals and exit codes belong to the tool itself.
func execReplace(path string, argv []string, env []string) error {
	return syscall.Exec(path, argv, env)
}
