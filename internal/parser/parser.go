// Package parser extracts import statements from source files.
//
// Each language gets its own Parser implementation. The rest of the program
// only talks to the Parser interface, so supporting a new language means
// adding one file here and one case in ForLanguage.
package parser

// Parser extracts the import specifiers a source file depends on.
type Parser interface {
	// Imports returns import specifiers exactly as written in the source
	// (for example "fmt", "./util", "..models", "react"). path is only used
	// for error messages. On a syntax error a parser may return the imports
	// it found together with a non-nil error.
	Imports(path string, src []byte) ([]string, error)
}

// ForLanguage returns the Parser for a language name as produced by
// scanner.DetectLanguage, or nil if the language is not supported yet.
func ForLanguage(lang string) Parser {
	switch lang {
	case "Go":
		return goParser{}
	case "Python":
		return pythonParser{}
	case "JavaScript", "TypeScript":
		return jsParser{}
	}
	return nil
}