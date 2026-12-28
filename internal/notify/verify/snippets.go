// Package verify holds the code receivers can copy to check that a webhook came from Tracelet.
// Each snippet is a real source file that the tests run against notify.Sign, so what the
// settings page shows is known to work.
package verify

import (
	_ "embed"
	"strings"
)

// ToleranceSeconds is how old a signed request the snippets accept, against replays.
const ToleranceSeconds = 300

type Snippet struct {
	Language string `json:"language"`
	Label    string `json:"label"`
	Code     string `json:"code"`
}

var (
	//go:embed verify.js
	nodeCode string
	//go:embed verify.py
	pythonCode string
	//go:embed verify.go
	goCode string
)

func Snippets() []Snippet {
	return []Snippet{
		{Language: "javascript", Label: "Node.js", Code: strings.TrimSpace(nodeCode)},
		{Language: "python", Label: "Python", Code: strings.TrimSpace(pythonCode)},
		{Language: "go", Label: "Go", Code: strings.TrimSpace(strings.TrimPrefix(goCode, "package verify\n"))},
	}
}
