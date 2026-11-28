package gitignore

import (
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	content := `
# comment
*.log
build/
/secret.txt
docs/generated
!keep.log
`
	m := Parse(strings.NewReader(content))

	tests := []struct {
		path  string
		isDir bool
		want  bool
	}{
		{"app.log", false, true},
		{"deep/nested/app.log", false, true}, // unanchored: any depth
		{"keep.log", false, false},           // negated by "!keep.log"
		{"build", true, true},                // dir-only rule matches a dir
		{"build", false, false},              // ...but not a file named build
		{"secret.txt", false, true},          // anchored at root
		{"sub/secret.txt", false, false},     // anchored: not at depth
		{"docs/generated", true, true},       // slash in middle -> anchored
		{"other/docs/generated", true, false},
		{"main.go", false, false},
	}
	for _, tt := range tests {
		if got := m.Match(tt.path, tt.isDir); got != tt.want {
			t.Errorf("Match(%q, dir=%v) = %v, want %v", tt.path, tt.isDir, got, tt.want)
		}
	}
}

func TestNilMatcher(t *testing.T) {
	var m *Matcher
	if m.Match("anything", false) {
		t.Error("nil Matcher should ignore nothing")
	}
}
