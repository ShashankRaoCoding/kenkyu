// Command kenkyu is a launcher. It ships a Python interpreter, installs the
// kensen and kenryu plugins from PyPI (behind a small local setup page) and
// tells each plugin which interpreter to use via --interpreter, so the
// plugins stay separate programs (and keep their own licences) while users
// get a single download.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// version is overridden at build time:
//
//	go build -ldflags "-X main.version=v0.1.0"
var version = "dev"

const (
	toolKensen = "kensen" // literature review and writing tool
	toolKenryu = "kenryu" // node-based workflow tool
	defaultCmd = toolKensen
)

const usage = `kenkyu - launcher for kensen and kenryu

usage:
  kenkyu [args...]              run kensen (default); first run opens setup
  kenkyu setup [--no-open]      install or update the plugins (opens a page)
  kenkyu kensen [args...]       run kensen
  kenkyu kenryu [args...]       run kenryu
  kenkyu python [args...]       run the bundled Python (in the user venv)
  kenkyu pip [args...]          shorthand for: kenkyu python -m pip [args...]
  kenkyu doctor                 show where everything was found
  kenkyu version                print the launcher version
  kenkyu help                   show this help

kensen and kenryu are started with:  --interpreter <path-to-python>
unless you pass --interpreter yourself.

environment:
  KENKYU_HOME    install root (default: folder containing this executable)
  KENKYU_DATA    per-user data dir holding the venv (default: OS user data dir)
  KENKYU_PYTHON  use this interpreter instead of the bundled one
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "kenkyu:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd, rest := defaultCmd, args
	if len(args) > 0 {
		switch first := args[0]; first {
		case "help", "-h", "--help":
			fmt.Print(usage)
			return nil
		case "version", "-v", "--version":
			fmt.Println("kenkyu", version)
			return nil
		case toolKensen, toolKenryu, "python", "pip", "doctor", "setup":
			cmd, rest = first, args[1:]
		default:
			if !strings.HasPrefix(first, "-") {
				return fmt.Errorf("unknown command %q (try: kenkyu help)", first)
			}
			// A leading flag belongs to the default tool.
		}
	}

	layout, err := ResolveLayout()
	if err != nil {
		return err
	}

	if cmd == "doctor" {
		doctor(layout)
		return nil
	}

	if cmd == "setup" {
		return runSetup(layout, rest)
	}

	interp, err := ResolveInterpreter(layout)
	if err != nil {
		return err
	}
	env := childEnv(layout, interp)

	switch cmd {
	case "python":
		return launch(interp.Path, rest, env)
	case "pip":
		return launch(interp.Path, append([]string{"-m", "pip"}, rest...), env)
	default: // kensen, kenryu
		tool := ToolPath(interp.Path, cmd)
		if !isFile(tool) {
			// A bare `kenkyu` with nothing installed is a first run: set up.
			if len(args) == 0 {
				if err := runSetup(layout, nil); err != nil {
					return err
				}
				interp, err = ResolveInterpreter(layout)
				if err != nil {
					return err
				}
				env = childEnv(layout, interp)
				tool = ToolPath(interp.Path, toolKensen)
				if !isFile(tool) {
					return fmt.Errorf("%s is not installed (run: kenkyu setup)", toolKensen)
				}
				return launch(tool, withInterpreterFlag(nil, interp.Path), env)
			}
			return fmt.Errorf("%s is not installed (run: kenkyu setup)", cmd)
		}
		return launch(tool, withInterpreterFlag(rest, interp.Path), env)
	}
}

// withInterpreterFlag prepends --interpreter <path> unless the caller already
// supplied one. It goes first so it is a global flag, ahead of any subcommand
// the tool itself defines.
func withInterpreterFlag(args []string, python string) []string {
	for _, a := range args {
		if a == "--interpreter" || strings.HasPrefix(a, "--interpreter=") {
			return args
		}
		if a == "--" { // everything after is positional
			break
		}
	}
	return append([]string{"--interpreter", python}, args...)
}

// childEnv is the environment handed to tools: the parent's, plus the
// resolved layout so tools that prefer env vars to flags can use them.
func childEnv(l Layout, interp Interpreter) []string {
	env := os.Environ()
	env = append(env,
		"KENKYU_HOME="+l.Root,
		"KENKYU_DATA="+l.DataDir,
		"KENKYU_PYTHON="+interp.Path,
	)
	return env
}

// launch hands control to the target program.
func launch(path string, args []string, env []string) error {
	argv := append([]string{path}, args...)
	if err := execReplace(path, argv, env); err != nil {
		return fmt.Errorf("starting %s: %w", path, err)
	}
	return nil
}

// doctor reports what the launcher can see, without creating anything.
func doctor(l Layout) {
	fmt.Println("kenkyu", version)
	fmt.Println("root:        ", l.Root)
	fmt.Println("data dir:    ", l.DataDir)
	fmt.Printf("%-12s %s\n", "python:", status(l.BundledPython()))
	fmt.Printf("%-12s %s\n", "venv:", status(l.VenvPython()))

	// Where the plugins would be, given the interpreter that will be used.
	py := l.VenvPython()
	switch {
	case os.Getenv("KENKYU_PYTHON") != "":
		py = os.Getenv("KENKYU_PYTHON")
		fmt.Println("interpreter: ", py, "(from KENKYU_PYTHON)")
	case l.BundledPython() != "":
		fmt.Println("interpreter: ", py, "(venv from bundled Python)")
	default:
		found := false
		for _, name := range []string{"python3", "python"} {
			if p, err := exec.LookPath(name); err == nil {
				fmt.Println("interpreter: ", py, "(venv from system Python "+p+")")
				found = true
				break
			}
		}
		if !found {
			fmt.Println("interpreter:  none found")
		}
	}
	for _, t := range plugins {
		fmt.Printf("%-12s %s\n", t+":", status(ToolPath(py, t)))
	}
}

func status(path string) string {
	if path == "" {
		return "missing"
	}
	if isFile(path) {
		return path
	}
	return path + " (missing)"
}
