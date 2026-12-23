package flow

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ShashankRaoCoding/kenrei/internal/child"
)

const startTimeout = 30 * time.Second

// launch runs kenryu and waits until it listens on port.
func launch(argv []string, port int, log child.Logf) (*child.Process, error) {
	p, err := child.Start("kenryu", argv, []string{"MPLBACKEND=Agg"}, startTimeout, log)
	if stopped, ok := errors.AsType[*child.Stopped](err); ok {
		return nil, startError(stopped, port)
	}
	return p, err
}

// startError explains the ways kenryu is known to fail before it is ready.
func startError(err *child.Stopped, port int) error {
	switch {
	case strings.Contains(err.Stderr, "unrecognized arguments: --kenkyu"):
		return errors.New("the installed kenryu is too old for kenrei (it has no --kenkyu): update it")
	case strings.Contains(err.Stderr, "Address already in use"):
		return fmt.Errorf("kenryu could not listen on port %d: something else is using it", port)
	}
	return err
}
