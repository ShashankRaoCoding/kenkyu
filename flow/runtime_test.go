package flow

import (
	"net"
	"strings"
	"testing"
	"time"
)

// A kenryu that ends while starting must be reported, not waited for, and
// must leave the Runtime usable.
func TestStartReportsAKenryuThatFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	// "go" is there wherever tests run, and fails on arguments it does not know.
	r := &Runtime{Command: "go no-such-command", Port: port, Nodes: t.TempDir()}
	done := make(chan error, 1)
	go func() {
		_, err := r.Start()
		r.Running()
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "kenryu stopped while starting") {
			t.Errorf("got %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Start hangs when kenryu fails to start")
	}
}
