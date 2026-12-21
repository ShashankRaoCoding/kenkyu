package flow

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	startTimeout = 30 * time.Second
	stopTimeout  = 3 * time.Second
)

// readyLine starts the line kenryu prints once it is listening.
const readyLine = "kenryu: ready "

type logf func(format string, args ...any)

// process is a kenryu that kenrei started.
type process struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser // kenryu exits when this closes
	exited chan struct{}  // closed when it has ended
}

// launch runs argv and waits until kenryu listens on port.
func launch(argv []string, port int, log logf) (*process, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1", "MPLBACKEND=Agg")
	stderr := &tail{}
	cmd.Stderr = io.MultiWriter(stderr, logWriter(log))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting kenryu (%s): %w", strings.Join(argv, " "), err)
	}
	p := &process{cmd: cmd, stdin: stdin, exited: make(chan struct{})}
	ready := make(chan struct{})
	go follow(stdout, ready, log)
	go p.wait(log)

	select {
	case <-ready:
		return p, nil
	case <-p.exited:
		return nil, startError(stderr.String(), port)
	case <-time.After(startTimeout):
		cmd.Process.Kill()
		return nil, errors.New("kenryu did not start within 30 seconds")
	}
}

// follow logs what kenryu prints, and closes ready at the line saying it is.
func follow(stdout io.Reader, ready chan<- struct{}, log logf) {
	sc := bufio.NewScanner(stdout)
	isReady := false
	for sc.Scan() {
		if !isReady && strings.HasPrefix(sc.Text(), readyLine) {
			isReady = true
			close(ready)
			continue
		}
		log("kenryu: %s", sc.Text())
	}
}

func (p *process) wait(log logf) {
	if err := p.cmd.Wait(); err != nil {
		log("kenryu stopped: %v", err)
	}
	close(p.exited)
}

// stop asks kenryu to exit, and kills it if it does not.
func (p *process) stop() {
	p.stdin.Close()
	select {
	case <-p.exited:
	case <-time.After(stopTimeout):
		p.cmd.Process.Kill()
	}
}

// startError explains, from its stderr, why kenryu ended before it was ready.
func startError(stderr string, port int) error {
	t := stderr
	switch {
	case strings.Contains(t, "unrecognized arguments: --kenkyu"):
		return errors.New("the installed kenryu is too old for kenrei (it has no --kenkyu): update it")
	case strings.Contains(t, "Address already in use"):
		return fmt.Errorf("kenryu could not listen on port %d: something else is using it", port)
	case t == "":
		return errors.New("kenryu stopped while starting")
	}
	lines := strings.Split(t, "\n")
	if len(lines) > 8 {
		lines = lines[len(lines)-8:]
	}
	return fmt.Errorf("kenryu stopped while starting:\n%s", strings.Join(lines, "\n"))
}
