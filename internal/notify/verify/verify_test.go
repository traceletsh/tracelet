package verify

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/notify"
)

const secret = "whsec_demo"

var body = []byte(`{"type":"issue.created","issue":{"title":"ZeroDivisionError: division by zero"}}`)

type testCase struct {
	Name   string `json:"name"`
	Body   string `json:"body"`
	Header string `json:"header"`
	Secret string `json:"secret"`
	OK     bool   `json:"ok"`
}

// cases are what every snippet must accept or refuse, in this order.
func cases() []testCase {
	now := notify.Sign(secret, time.Now(), body)
	return []testCase{
		{"signed", string(body), now, secret, true},
		{"changed body", string(body) + " ", now, secret, false},
		{"wrong secret", string(body), now, "whsec_other", false},
		{"too old", string(body), notify.Sign(secret, time.Now().Add(-time.Hour), body), secret, false},
		{"from the future", string(body), notify.Sign(secret, time.Now().Add(time.Hour), body), secret, false},
		{"no signature", string(body), "t=1", secret, false},
		{"garbage", string(body), "garbage", secret, false},
	}
}

func want() string {
	var out []string
	for _, c := range cases() {
		out = append(out, fmt.Sprint(c.OK))
	}
	return strings.Join(out, " ")
}

func TestGo(t *testing.T) {
	for _, c := range cases() {
		if got := VerifyTracelet([]byte(c.Body), c.Header, c.Secret, ToleranceSeconds*time.Second); got != c.OK {
			t.Errorf("%s: got %v", c.Name, got)
		}
	}
}

// run executes a snippet with a footer that checks every case and prints the results.
func run(t *testing.T, interpreter, file, footer string) string {
	t.Helper()
	path, err := exec.LookPath(interpreter)
	if err != nil {
		t.Skipf("%s is not installed", interpreter)
	}
	code, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	ext := filepath.Ext(file)
	if ext == ".js" {
		// An ES module, as the snippet's import is.
		ext = ".mjs"
	}
	script := filepath.Join(t.TempDir(), "check"+ext)
	if err := os.WriteFile(script, append(code, footer...), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), path, script).CombinedOutput() //nolint:gosec // runs the repository's own snippet
	if err != nil {
		t.Fatalf("%s: %v\n%s", interpreter, err, out)
	}
	return strings.TrimSpace(string(out))
}

func jsonCases(t *testing.T) string {
	t.Helper()
	b, err := json.Marshal(cases())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestNode(t *testing.T) {
	footer := fmt.Sprintf(`
const cases = %s
console.log(cases.map((c) => verifyTracelet(c.body, c.header, c.secret)).join(' '))
`, jsonCases(t))
	if got := run(t, "node", "verify.js", footer); got != want() {
		t.Fatalf("node = %q, want %q", got, want())
	}
}

func TestPython(t *testing.T) {
	footer := fmt.Sprintf(`

import json
cases = json.loads(%q)
print(" ".join(str(verify_tracelet(c["body"].encode(), c["header"], c["secret"])).lower() for c in cases))
`, jsonCases(t))
	if got := run(t, "python3", "verify.py", footer); got != want() {
		t.Fatalf("python = %q, want %q", got, want())
	}
}

func TestSnippets(t *testing.T) {
	for _, s := range Snippets() {
		if strings.HasPrefix(s.Code, "package") || s.Label == "" {
			t.Errorf("%s snippet = %q…", s.Language, s.Code[:20])
		}
		if s.Language != "go" && !strings.Contains(s.Code, "= "+fmt.Sprint(ToleranceSeconds)) {
			t.Errorf("the %s snippet's default tolerance is not %d seconds", s.Language, ToleranceSeconds)
		}
	}
}
