// Package child runs the helper programs kenrei starts (kenryu and tenbin).
// A helper prints "<name>: ready ..." once it is listening, and exits when
// its standard input, a pipe from kenrei, closes.
package child

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const stopTimeout = 3 * time.Second

// Logf logs one line.
type Logf func(format string, args ...any)

// Process is a helper that kenrei started.
type Process struct {
	Ready  string        // what the helper's ready line said after "ready "
	Exited chan struct{} // closed when it has ended

	cmd   *exec.Cmd
	stdin io.WriteCloser // the helper exits when this closes
}

// Stopped is the error when a helper ends before it is ready.
type Stopped struct {
	Name   string
	Stderr string // the end of what it said
}

func (e *Stopped) Error() string {
	if e.Stderr == "" {
		return e.Name + " stopped while starting"
	}
	lines := strings.Split(e.Stderr, "\n")
	if len(lines) > 8 {
		lines = lines[len(lines)-8:]
	}
	return e.Name + " stopped while starting:\n" + strings.Join(lines, "\n")
}

// Start runs argv, with env added to kenrei's own environment, and waits
// until the helper called name says it is ready.
func Start(name string, argv, env []string, timeout time.Duration, log Logf) (*Process, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(append(os.Environ(), "PYTHONUNBUFFERED=1"), env...)
	stderr := &tail{}
	cmd.Stderr = io.MultiWriter(stderr, lineLogger{name, log})
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting %s (%s): %w", name, strings.Join(argv, " "), err)
	}
	p := &Process{cmd: cmd, stdin: stdin, Exited: make(chan struct{})}
	ready := make(chan string, 1)
	go follow(name, stdout, ready, log)
	go p.wait(name, log)

	select {
	case p.Ready = <-ready:
		return p, nil
	case <-p.Exited:
		return nil, &Stopped{Name: name, Stderr: stderr.String()}
	case <-time.After(timeout):
		cmd.Process.Kill()
		return nil, fmt.Errorf("%s did not start within %s", name, timeout)
	}
}

// follow logs what the helper prints, and sends the rest of its ready line.
func follow(name string, stdout io.Reader, ready chan<- string, log Logf) {
	sc := bufio.NewScanner(stdout)
	isReady := false
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(sc.Text(), name+": ready "); ok && !isReady {
			isReady = true
			ready <- rest
			continue
		}
		log("%s: %s", name, sc.Text())
	}
}

func (p *Process) wait(name string, log Logf) {
	if err := p.cmd.Wait(); err != nil {
		log("%s stopped: %v", name, err)
	}
	close(p.Exited)
}

// Stop asks the helper to exit, and kills it if it does not.
func (p *Process) Stop() {
	p.stdin.Close()
	select {
	case <-p.Exited:
	case <-time.After(stopTimeout):
		p.cmd.Process.Kill()
	}
}
