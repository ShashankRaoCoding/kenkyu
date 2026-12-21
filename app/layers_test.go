// Package app holds kenrei's logic, one package per feature. This test keeps
// it apart from the browser: handlers call app, never the other way round.
package app

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestLogicKnowsNothingOfHTTP(t *testing.T) {
	banned := []string{"net/http", "github.com/ShashankRaoCoding/kenrei/ui", "github.com/ShashankRaoCoding/kenrei/server"}
	files := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		files++
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			name, _ := strconv.Unquote(imp.Path.Value)
			for _, b := range banned {
				if name == b {
					t.Errorf("%s imports %s: read the request in ui and pass plain arguments", path, name)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("found no files to check")
	}
}
