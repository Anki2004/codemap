package parser

import (
	"regexp"
	"strings"
)

var (
	// from x.y import z   /   from . import z   /   from ..pkg import z
	pyFrom = regexp.MustCompile(`(?m)^[ \t]*from[ \t]+(\.*[\w.]*)[ \t]+import\b`)
	// import a, b.c as d
	pyImport = regexp.MustCompile(`(?m)^[ \t]*import[ \t]+([^\n#;]+)`)
)

// pythonParser is regex based. Known limitations (good exercises):
// imports inside docstrings/strings are also matched, and "from x import y"
// records only "x", not whether y is a submodule.
type pythonParser struct{}

func (pythonParser) Imports(_ string, src []byte) ([]string, error) {
	var out []string

	for _, m := range pyFrom.FindAllSubmatch(src, -1) {
		if len(m[1]) > 0 {
			out = append(out, string(m[1]))
		}
	}
	for _, m := range pyImport.FindAllSubmatch(src, -1) {
		// "os, sys as system" -> ["os", "sys"]
		for _, part := range strings.Split(string(m[1]), ",") {
			if fields := strings.Fields(part); len(fields) > 0 {
				out = append(out, fields[0])
			}
		}
	}
	return out, nil
}