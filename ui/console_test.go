package ui

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// TestDeckConsole runs the deck console's own tests (testdata/console_test.mjs)
// under Node. The console is browser code, so they are skipped where Node is
// missing or too old to read the .js files as modules.
func TestDeckConsole(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	v, _ := exec.Command(node, "--version").Output()
	major, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(string(v)), "v"), ".")
	if n, _ := strconv.Atoi(major); n < 22 {
		t.Skipf("node %s is older than 22", strings.TrimSpace(string(v)))
	}
	if out, err := exec.Command(node, "--test", "testdata/console_test.mjs").CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
