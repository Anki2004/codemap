package parser

import "regexp"

// Each pattern captures the module specifier in group 1.
var jsPatterns = []*regexp.Regexp{
	// import x from 'a' | import {x} from 'a' | import 'a' | export * from 'a'
	regexp.MustCompile(`\b(?:import|export)\s+(?:[^'";]*?\s*\bfrom\s*)?['"]([^'"\n]+)['"]`),
	// require('a')
	regexp.MustCompile(`\brequire\(\s*['"]([^'"\n]+)['"]\s*\)`),
	// dynamic import('a')
	regexp.MustCompile(`\bimport\(\s*['"]([^'"\n]+)['"]\s*\)`),
}

// jsParser handles JavaScript and TypeScript. It is regex based, so imports
// that appear inside strings or comments can produce false positives.
type jsParser struct{}

func (jsParser) Imports(_ string, src []byte) ([]string, error) {
	var out []string
	for _, re := range jsPatterns {
		for _, m := range re.FindAllSubmatch(src, -1) {
			out = append(out, string(m[1]))
		}
	}
	return out, nil
}