package main

import (
	"reflect"
	"testing"
)

func TestWithInterpreterFlag(t *testing.T) {
	const py = "/opt/py/bin/python"
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"no args", nil, []string{"--interpreter", py}},
		{"prepended before subcommand", []string{"run", "flow.json"},
			[]string{"--interpreter", py, "run", "flow.json"}},
		{"explicit flag kept", []string{"--interpreter", "/x/python", "run"},
			[]string{"--interpreter", "/x/python", "run"}},
		{"explicit =form kept", []string{"--interpreter=/x/python"},
			[]string{"--interpreter=/x/python"}},
		{"after -- is positional", []string{"run", "--", "--interpreter"},
			[]string{"--interpreter", py, "run", "--", "--interpreter"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := withInterpreterFlag(tc.in, py)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestResolveLayoutEnvOverrides(t *testing.T) {
	t.Setenv("KENKYU_HOME", "/tmp/kk-root")
	t.Setenv("KENKYU_DATA", "/tmp/kk-data")
	l, err := ResolveLayout()
	if err != nil {
		t.Fatal(err)
	}
	if l.Root != "/tmp/kk-root" || l.DataDir != "/tmp/kk-data" {
		t.Errorf("unexpected layout: %+v", l)
	}
	if got := l.ToolPath("kensho"); got != "/tmp/kk-root/bin/"+exeName("kensho") {
		t.Errorf("ToolPath = %q", got)
	}
}
