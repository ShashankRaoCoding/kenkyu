// Package problem holds the errors kenrei's logic returns when the request
// itself is at fault, rather than the library or the network. The logic says
// what kind of problem it is; package ui decides which HTTP status that is.
package problem

import (
	"errors"
	"fmt"
)

// Kind is what is wrong with a request.
type Kind int

const (
	Invalid     Kind = iota + 1 // the input makes no sense
	NotReady                    // something has to happen first
	NotFound                    // a named part of something does not exist
	TooLarge                    // over a size limit
	Unsupported                 // a file type kenrei does not keep
	Undrawable                  // a figure that cannot be drawn
	Unavailable                 // a feature that is switched off
)

// Error is a problem to show the user as it is.
type Error struct {
	Kind    Kind
	Message string
}

func (e *Error) Error() string { return e.Message }

// New makes an Error with a formatted message.
func New(k Kind, format string, args ...any) error {
	return &Error{Kind: k, Message: fmt.Sprintf(format, args...)}
}

// From gives err's message a Kind. A nil err stays nil.
func From(k Kind, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Kind: k, Message: err.Error()}
}

// KindOf returns err's Kind, or 0 when err is not a problem with the request.
func KindOf(err error) Kind {
	var p *Error
	if errors.As(err, &p) {
		return p.Kind
	}
	return 0
}
