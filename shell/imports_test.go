package shell_test

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// outside is each import of a code file at the top of fsys that is neither the standard library's,
// whose first element holds no dot, nor this module's table of best-fit runes. It also answers how
// many code files it read.
func outside(fsys fs.FS) (found []string, files int, err error) {
	names, err := fs.Glob(fsys, "*.go")
	if err != nil {
		return nil, 0, fmt.Errorf("listing the code files: %w", err)
	}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, files, fmt.Errorf("reading a code file: %w", err)
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
		if err != nil {
			return nil, files, fmt.Errorf("parsing a code file: %w", err)
		}
		files++
		for _, i := range f.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				return nil, files, fmt.Errorf("an import's path: %w", err)
			}
			first, _, _ := strings.Cut(p, "/")
			if strings.Contains(first, ".") && p != "github.com/birdtable/go-shell/internal/bestfit" {
				found = append(found, name+" imports "+p)
			}
		}
	}
	return found, files, nil
}

// What it costs when this fails: a program that only quotes a line builds a parser it never calls.
func TestShellImportsTheStandardLibraryAlone(t *testing.T) {
	t.Parallel()
	found, files, err := outside(os.DirFS("."))
	if err != nil || files == 0 || len(found) != 0 {
		t.Errorf("%d files, %q, %v", files, found, err)
	}
	planted := fstest.MapFS{
		"a.go": {Data: []byte("package shell\n\nimport (\n\t\"strings\"\n\n\t\"mvdan.cc/sh/v3/syntax\"\n)\n")},
	}
	found, _, err = outside(planted)
	if want := []string{"a.go imports mvdan.cc/sh/v3/syntax"}; err != nil || !slices.Equal(found, want) {
		t.Errorf("a planted import: %q, %v, want %q", found, err, want)
	}
}
