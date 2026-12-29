package sourcemap

import (
	"strings"
	"testing"
)

// at finds a marker in code and returns its position, the code without it and the column
// in UTF-16 code units.
func at(t *testing.T, code string) (string, pos) {
	t.Helper()
	i := strings.Index(code, "@")
	if i < 0 {
		t.Fatalf("no @ in %q", code)
	}
	src := code[:i] + code[i+1:]
	line := strings.Count(src[:i], "\n")
	start := strings.LastIndex(src[:i], "\n") + 1
	col := 0
	for _, r := range src[start:i] {
		col++
		if r >= 0x10000 {
			col++
		}
	}
	return src, pos{line, col}
}

// TestInnermostScope finds the function around a position, marked @, in minified code, and
// checks which name in the minified code would name it.
func TestInnermostScope(t *testing.T) {
	for _, c := range []struct {
		name, code, want, class string
		arrow                   bool
	}{
		{"declaration", `function a(b){return @b.c}`, "a", "", false},
		{"expression assigned", `var x=function(b){@throw b}`, "x", "", false},
		{"member assigned", `e.prototype.go=function(){@}`, "go", "", false},
		{"generator", `function*g(){yield @1}`, "g", "", false},
		{"async", `async function h(){await @1}`, "h", "", false},
		{"arrow assigned", `const f=(a,b)=>{@}`, "f", "", true},
		{"arrow expression", `const f=a=>@a+1,g=2`, "f", "", true},
		{"arrow callback", `x.map(r=>@t(r.p))`, "", "", true},
		{"async arrow", `let k=async()=>{@}`, "k", "", true},
		{"object key", `({go:function(){@}})`, "go", "", false},
		{"object arrow", `({go:()=>@1})`, "go", "", true},
		{"object method", `({go(a){@}})`, "go", "", false},
		{"class method", `class Cart{total(){@}}`, "total", "Cart", false},
		{"static method", `class A extends B{static make(){@}}`, "make", "A", false},
		{"class expression", `const C=class{run(){@}}`, "run", "C", false},
		{"getter", `class A{get n(){return @1}}`, "n", "A", false},
		{"private method", `class A{#p(){@}}`, "#p", "A", false},
		{"nested", `function a(){function b(){@}}`, "b", "", false},
		{"after an inner function", `function a(){function b(){}@}`, "a", "", false},
		{"string with braces", `function a(){var s="}{";@}`, "a", "", false},
		{"template with braces", "function a(){var s=`${{b:1}.b}}`;@}", "a", "", false},
		{"regex with braces", `function a(){if(x)/[}{]/.test(y);@}`, "a", "", false},
		{"division", `function a(){var c=d/2,e=f/3;@}`, "a", "", false},
		{"comment with braces", `function a(){/* } */@}`, "a", "", false},
		{"control flow is no method", `function a(){if(b){@}}`, "a", "", false},
		{"non-ASCII before", `var s="😀";function a(){@}`, "a", "", false},
	} {
		src, p := at(t, c.code)
		s, ok := findScopes(src).innermost(p)
		if !ok {
			t.Errorf("%s: no scope around %v", c.name, p)
			continue
		}
		if s.name.text != c.want || s.name.ok != (c.want != "") || s.class.text != c.class || s.arrow != c.arrow {
			t.Errorf("%s: scope %+v; want name %q, class %q, arrow %v", c.name, s, c.want, c.class, c.arrow)
		}
	}
	src, p := at(t, `var a=1;@b()`)
	if s, ok := findScopes(src).innermost(p); ok {
		t.Errorf("top level is in %+v", s)
	}
}

func TestTokenizeNeverStalls(t *testing.T) {
	for _, src := range []string{"", "`", "`${", "/", "'", "\"\\", "a\\", "#", "/[", "0x1e+", "\x00\xff", "}}}", "((("} {
		tokenize(src)
		findScopes(src)
	}
}

func TestDeclaredAt(t *testing.T) {
	for _, c := range []struct {
		line  string
		col   int
		arrow bool
		want  string
	}{
		{"export function parsePrice(input) {", 0, false, "parsePrice"},
		{"export default async function* gen() {", 0, false, "gen"},
		{"  static async total() {", 2, false, "total"},
		{"const checkout = (cart) => {", 17, true, "checkout"},
		{"const checkout = async (cart) => {", 17, true, "checkout"},
		{"const handler: Handler<Event> = (e) => {", 32, true, "handler"},
		{"  onClick: (e) => {", 11, true, "onClick"},
		{"  items.map((item) => parse(item))", 12, true, ""},
		{"x += () => 1", 5, true, ""},
		{"if (a == (b) => c)", 10, true, ""},
		{"return function () {", 7, false, ""},
		{"const 名前 = () => 1", 11, true, "名前"},
	} {
		if got := declaredAt([]string{c.line}, 0, c.col, c.arrow); got != c.want {
			t.Errorf("declaredAt(%q, %d) = %q, want %q", c.line, c.col, got, c.want)
		}
	}
}

// TestFunctionNames names the frames of the esbuild build from its minified file and map.
func TestFunctionNames(t *testing.T) {
	m, err := Parse(bundleFile(t, "sentry-cli-4.zip", "_/_/assets/app.js.map"))
	if err != nil {
		t.Fatal(err)
	}
	ss := findScopes(string(bundleFile(t, "sentry-cli-4.zip", "_/_/assets/app.js")))
	for frame, want := range map[[2]int]string{
		{2, 69}:  "parsePrice",
		{2, 165}: "checkout",
		{2, 172}: "",
		{2, 246}: "",
		{1, 50}:  "",
	} {
		if got := ss.functionName(m, pos{frame[0] - 1, frame[1] - 1}); got != want {
			t.Errorf("%d:%d = %q, want %q", frame[0], frame[1], got, want)
		}
	}
}
