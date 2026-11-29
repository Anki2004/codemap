package parser

import (
	goparser "go/parser" // aliased: our own package is also called "parser"
	"go/token"
	"strconv"
)

// goParser uses Go's real parser from the standard library, so it is exact
// (unlike the regex-based Python and JS parsers).
type goParser struct{}

func (goParser) Imports(path string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	// ImportsOnly stops parsing after the import block: fast and enough for us.
	f, err := goparser.ParseFile(fset, path, src, goparser.ImportsOnly)
	if f == nil {
		return nil, err
	}

	var out []string
	for _, spec := range f.Imports {
		p, uerr := strconv.Unquote(spec.Path.Value) // `"fmt"` -> fmt
		if uerr != nil || p == "C" {                // "C" is cgo, not a real package
			continue
		}
		out = append(out, p)
	}
	return out, err
}