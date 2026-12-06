// Command kensen is a launcher. It ships a Python interpreter alongside the
// kensen and kenryu tools and tells each tool which interpreter to use via
// --interpreter, so the tools themselves stay separate programs (and keep
// their own licences) while users get a single download.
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

const usage = `kensen - launcher for the kensen suite

usage:
  kensen [args...]              run kensen (default)
  kensen kensen [args...]       run kensen
  kensen kenryu [args...]       run kenryu
  kensen python [args...]       run the bundled Python (in the user venv)
  kensen pip [args...]          shorthand for: kensen python -m pip [args...]
  kensen doctor                 show where everything was found
  kensen version                print the launcher version
  kensen help                   show this help

kensen and kenryu are started with:  --interpreter <path-to-python>
unless you pass --interpreter yourself.

environment:
  KENKYU_HOME    install root (default: folder containing this executable)
  KENKYU_DATA    per-user data dir holding the venv (default: OS user data dir)
  KENKYU_PYTHON  use this interpreter instead of the bundled one
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "kensen:", err)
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
			fmt.Println("kensen", version)
			return nil
		case toolKensen, toolKenryu, "python", "pip", "doctor":
			cmd, rest = first, args[1:]
		default:
			if !strings.HasPrefix(first, "-") {
				return fmt.Errorf("unknown command %q (try: kensen help)", first)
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
		tool := layout.ToolPath(cmd)
		if !isFile(tool) {
			return fmt.Errorf("%s not found at %s (is the bundle complete? try: kensen doctor)", cmd, tool)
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
	fmt.Println("kensen", version)
	fmt.Println("root:        ", l.Root)
	fmt.Println("data dir:    ", l.DataDir)
	for _, t := range []string{toolKensen, toolKenryu} {
		fmt.Printf("%-12s %s\n", t+":", status(l.ToolPath(t)))
	}
	fmt.Printf("%-12s %s\n", "python:", status(l.BundledPython()))
	fmt.Printf("%-12s %s\n", "venv:", status(l.VenvPython()))

	switch {
	case os.Getenv("KENKYU_PYTHON") != "":
		fmt.Println("interpreter: ", os.Getenv("KENKYU_PYTHON"), "(from KENKYU_PYTHON)")
	case l.BundledPython() != "":
		fmt.Println("interpreter: ", l.VenvPython(), "(venv from bundled Python)")
	default:
		for _, name := range []string{"python3", "python"} {
			if p, err := exec.LookPath(name); err == nil {
				fmt.Println("interpreter: ", p, "(system fallback)")
				return
			}
		}
		fmt.Println("interpreter:  none found")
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
