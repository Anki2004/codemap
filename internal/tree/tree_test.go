package tree

import "testing"

func TestRender(t *testing.T) {
	root := Build("proj", []string{
		"go.mod",
		"cmd/app/main.go",
		"cmd/app/util.go",
		"README.md",
	})

	want := `proj/
├── cmd/
│   └── app/
│       ├── main.go
│       └── util.go
├── README.md
└── go.mod
`
	if got := root.Render(); got != want {
		t.Errorf("Render mismatch.\ngot:\n%s\nwant:\n%s", got, want)
	}
}
