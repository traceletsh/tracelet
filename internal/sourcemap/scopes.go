package sourcemap

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Functions in minified code are mostly renamed to a letter, inlined or anonymous, so a
// frame's name in a stack trace says little. Scopes finds the function around a position in
// the minified file and where its name is, so the source map can tell what it was called:
// the same approach as Sentry's.

// pos is a zero-based line and column, the column in UTF-16 code units as stack traces and
// source maps count it.
type pos struct{ line, col int }

func (p pos) before(q pos) bool { return p.line < q.line || p.line == q.line && p.col < q.col }

// nameRef is where a function's name is in the minified code, when it has one there.
type nameRef struct {
	ok   bool
	at   pos
	text string
}

type scope struct {
	start, end pos
	name       nameRef
	// class is the name of the class a method belongs to.
	class nameRef
	// arrow functions start at their parameters, so only what they are assigned to names them.
	arrow bool
}

// scopes lists the functions of a minified file.
type scopes []scope

func (ss scopes) weight() int64 { return int64(len(ss))*80 + 64 }

// innermost returns the function that holds p: of those around it, the one that starts last.
func (ss scopes) innermost(p pos) (scope, bool) {
	var best scope
	found := false
	for _, s := range ss {
		if p.before(s.start) || !p.before(s.end) {
			continue
		}
		if !found || best.start.before(s.start) {
			best, found = s, true
		}
	}
	return best, found
}

// functionName is the original name of the function around a position of the minified file,
// with its class for a method, or empty when it cannot be told.
func (ss scopes) functionName(m *Map, p pos) string {
	s, ok := ss.innermost(p)
	if !ok {
		return ""
	}
	name := originalName(m, s.name, s.start, s.arrow)
	if name != "" && s.class.ok {
		if class := originalName(m, s.class, pos{-1, -1}, false); class != "" {
			name = class + "." + name
		}
	}
	return name
}

// originalName maps a name in the minified code to the one written, or, for a function with
// none there, reads what the source declares where the function starts.
func originalName(m *Map, n nameRef, start pos, arrow bool) string {
	if n.ok {
		if tok, ok := m.Lookup(n.at.line, n.at.col); ok {
			if tok.Name != "" {
				return tok.Name
			}
			if name := declaredAt(tok.SourceLines(), tok.Line, tok.Column, false); name != "" {
				return name
			}
		}
		return n.text
	}
	if start.line < 0 {
		return ""
	}
	tok, ok := m.Lookup(start.line, start.col)
	if !ok {
		return ""
	}
	return declaredAt(tok.SourceLines(), tok.Line, tok.Column, arrow)
}

// Words that come before a function's name in a declaration, which naming skips.
var declarationWords = map[string]bool{
	"export": true, "default": true, "async": true, "function": true, "static": true,
	"get": true, "set": true, "const": true, "let": true, "var": true, "public": true,
	"private": true, "protected": true, "override": true, "readonly": true,
}

// declaredAt reads the name of the function written at a position of the original source:
// `function name(`, `name(` for a method, or `name =` and `name:` before an arrow function.
func declaredAt(lines []string, line, col int, arrow bool) string {
	if line < 0 || line >= len(lines) {
		return ""
	}
	text := lines[line]
	at := byteOffset(text, col)
	rest := text[at:]
	if arrow {
		rest = strings.TrimLeft(strings.TrimPrefix(strings.TrimLeft(rest, " \t"), "async"), " \t")
		if leadingIdent(rest) == "" && !strings.HasPrefix(rest, "(") {
			return ""
		}
		rest = ""
	}
	for {
		rest = strings.TrimLeft(rest, " \t*")
		word := leadingIdent(rest)
		if word == "" {
			break
		}
		if !declarationWords[word] {
			if keywords[word] {
				return ""
			}
			return word
		}
		rest = rest[len(word):]
	}
	// An arrow function starts at its parameters; its name is the one it is assigned to.
	before := strings.TrimRight(text[:at], " \t")
	before = strings.TrimRight(strings.TrimSuffix(before, "async"), " \t")
	switch {
	case strings.HasSuffix(before, "="):
		before = before[:len(before)-1]
		// Not a comparison or a compound assignment such as +=.
		if before != "" && strings.ContainsRune("=!<>+-*/%&|^?", rune(before[len(before)-1])) {
			return ""
		}
		before = strings.TrimRight(before, " \t")
		// TypeScript puts a type between the name and the '=', as in `const name: Handler =`.
		if m := annotated.FindStringSubmatch(before); m != nil {
			return m[1]
		}
	case strings.HasSuffix(before, ":"):
		before = strings.TrimRight(before[:len(before)-1], " \t")
	default:
		return ""
	}
	name := trailingIdent(before)
	if keywords[name] {
		return ""
	}
	return name
}

var annotated = regexp.MustCompile(`(?:^|[\s,;{(])(?:const|let|var|readonly|private|public|protected|static)?\s*([\p{L}$_][\p{L}\p{N}$_]*)\??:\s*[^=:(){}]+$`)

func leadingIdent(s string) string {
	for i, r := range s {
		if !isIdentRune(r, i == 0) {
			return s[:i]
		}
	}
	return s
}

func trailingIdent(s string) string {
	i := len(s)
	for i > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:i])
		if !isIdentRune(r, false) {
			break
		}
		i -= size
	}
	name := s[i:]
	if name == "" || !isIdentRune([]rune(name)[0], true) {
		return ""
	}
	return name
}

// byteOffset converts a column in UTF-16 code units to a byte offset in the line.
func byteOffset(line string, col int) int {
	units := 0
	for i, r := range line {
		if units >= col {
			return i
		}
		units++
		if r >= 0x10000 {
			units++
		}
	}
	return len(line)
}

func isIdentRune(r rune, first bool) bool {
	switch {
	case r == '$' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
		return true
	case r >= '0' && r <= '9':
		return !first
	case r < 0x80:
		return false
	}
	return unicode.IsLetter(r) || !first && (unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r))
}

// Reserved words, which are never a function's name.
var keywords = map[string]bool{
	"break": true, "case": true, "catch": true, "class": true, "const": true, "continue": true,
	"debugger": true, "default": true, "delete": true, "do": true, "else": true, "export": true,
	"extends": true, "finally": true, "for": true, "function": true, "if": true, "import": true,
	"in": true, "instanceof": true, "new": true, "return": true, "super": true, "switch": true,
	"this": true, "throw": true, "try": true, "typeof": true, "var": true, "void": true,
	"while": true, "with": true, "yield": true, "let": true, "await": true, "true": true,
	"false": true, "null": true,
}

type tokenKind uint8

const (
	tokIdent tokenKind = iota
	tokPunct
	tokString
	tokTemplate
	tokRegex
	tokNumber
)

type token struct {
	kind       tokenKind
	text       string
	start, end pos
}

func (t token) is(kind tokenKind, text string) bool { return t.kind == kind && t.text == text }

// Words after which a '/' starts a regular expression rather than dividing.
var regexAfter = map[string]bool{
	"return": true, "typeof": true, "instanceof": true, "in": true, "of": true, "new": true,
	"delete": true, "void": true, "throw": true, "case": true, "do": true, "else": true,
	"yield": true, "await": true,
}

var punctuators = []string{
	">>>=", "...", "===", "!==", "**=", "<<=", ">>=", ">>>", "&&=", "||=", "??=",
	"=>", "==", "!=", "<=", ">=", "&&", "||", "??", "?.", "++", "--", "+=", "-=", "*=", "/=",
	"%=", "&=", "|=", "^=", "**", "<<", ">>",
}

type scanner struct {
	src  string
	i    int
	at   pos
	toks []token
	// braces tells, for each open brace, whether it opened a template's ${.
	braces []bool
	// parens tells, for each open parenthesis, whether it holds the condition of an if, for,
	// while or with, after which a '/' starts a regular expression.
	parens        []bool
	closedControl bool
}

func (s *scanner) advance(n int) {
	for end := s.i + n; s.i < end && s.i < len(s.src); {
		c := s.src[s.i]
		switch {
		case c == '\n':
			s.at.line++
			s.at.col = 0
			s.i++
		case c < 0x80:
			s.at.col++
			s.i++
		default:
			r, size := utf8.DecodeRuneInString(s.src[s.i:])
			s.at.col++
			if r >= 0x10000 {
				s.at.col++
			}
			s.i += size
		}
	}
}

func (s *scanner) emit(kind tokenKind, start pos, from int) {
	t := token{kind: kind, start: start, end: s.at}
	if kind == tokIdent || kind == tokPunct {
		t.text = s.src[from:s.i]
	}
	s.toks = append(s.toks, t)
}

func (s *scanner) regexAllowed() bool {
	if len(s.toks) == 0 {
		return true
	}
	prev := s.toks[len(s.toks)-1]
	switch prev.kind {
	case tokPunct:
		if prev.text == ")" {
			return s.closedControl
		}
		return prev.text != "]" && prev.text != "}"
	case tokIdent:
		return regexAfter[prev.text]
	}
	return false
}

// tokenize splits minified JavaScript into tokens. It never fails: what it cannot read it
// skips, as the worst outcome is a frame left with the name it came with.
func tokenize(src string) []token {
	s := &scanner{src: src}
	for s.i < len(s.src) {
		c := s.src[s.i]
		start, from := s.at, s.i
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			s.advance(1)
		case c == '/' && s.i+1 < len(s.src) && s.src[s.i+1] == '/':
			end := strings.IndexByte(s.src[s.i:], '\n')
			if end < 0 {
				end = len(s.src) - s.i
			}
			s.advance(end)
		case c == '/' && s.i+1 < len(s.src) && s.src[s.i+1] == '*':
			end := strings.Index(s.src[s.i+2:], "*/")
			if end < 0 {
				s.advance(len(s.src))
				continue
			}
			s.advance(end + 4)
		case c == '"' || c == '\'':
			s.quoted(c)
			s.emit(tokString, start, from)
		case c == '`':
			s.advance(1)
			s.template(start, from)
		case c == '}' && len(s.braces) > 0 && s.braces[len(s.braces)-1]:
			s.braces = s.braces[:len(s.braces)-1]
			s.advance(1)
			s.template(start, from)
		case c == '/' && s.regexAllowed():
			s.regex()
			s.emit(tokRegex, start, from)
		case c >= '0' && c <= '9' || c == '.' && s.i+1 < len(s.src) && s.src[s.i+1] >= '0' && s.src[s.i+1] <= '9':
			s.number()
			s.emit(tokNumber, start, from)
		case c == '#' || c == '\\' || c >= 0x80 || isIdentRune(rune(c), true):
			s.ident()
			if s.i == from {
				s.advance(1)
				continue
			}
			s.emit(tokIdent, start, from)
		default:
			s.punct()
			s.emit(tokPunct, start, from)
		}
	}
	return s.toks
}

func (s *scanner) quoted(q byte) {
	s.advance(1)
	for s.i < len(s.src) {
		switch s.src[s.i] {
		case '\\':
			s.advance(2)
		case q:
			s.advance(1)
			return
		case '\n':
			return
		default:
			s.advance(1)
		}
	}
}

// template reads a template literal up to its end or to a ${, after which its expression is
// read as tokens until the matching }.
func (s *scanner) template(start pos, from int) {
	for s.i < len(s.src) {
		switch {
		case s.src[s.i] == '\\':
			s.advance(2)
		case s.src[s.i] == '`':
			s.advance(1)
			s.emit(tokTemplate, start, from)
			return
		case strings.HasPrefix(s.src[s.i:], "${"):
			s.advance(2)
			s.emit(tokTemplate, start, from)
			s.braces = append(s.braces, true)
			return
		default:
			s.advance(1)
		}
	}
	s.emit(tokTemplate, start, from)
}

func (s *scanner) regex() {
	s.advance(1)
	inClass := false
	for s.i < len(s.src) {
		c := s.src[s.i]
		switch {
		case c == '\\':
			s.advance(2)
			continue
		case c == '\n':
			return
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c == '/' && !inClass:
			s.advance(1)
			for s.i < len(s.src) && isIdentRune(rune(s.src[s.i]), false) {
				s.advance(1)
			}
			return
		}
		s.advance(1)
	}
}

func (s *scanner) number() {
	for s.i < len(s.src) {
		c := s.src[s.i]
		switch {
		case c == '.' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			s.advance(1)
		case (c == '+' || c == '-') && (s.src[s.i-1] == 'e' || s.src[s.i-1] == 'E') && !strings.HasPrefix(strings.ToLower(s.src[max(0, s.i-3):s.i]), "0x"):
			s.advance(1)
		default:
			return
		}
	}
}

func (s *scanner) ident() {
	if s.i < len(s.src) && s.src[s.i] == '#' {
		s.advance(1)
	}
	for s.i < len(s.src) {
		if s.src[s.i] == '\\' {
			s.advance(2)
			continue
		}
		r, size := utf8.DecodeRuneInString(s.src[s.i:])
		if !isIdentRune(r, false) {
			return
		}
		s.advance(size)
	}
}

func (s *scanner) punct() {
	rest := s.src[s.i:]
	for _, p := range punctuators {
		if strings.HasPrefix(rest, p) {
			// "?." followed by a digit is a conditional and a number, as in a?.5:1.
			if p == "?." && len(rest) > 2 && rest[2] >= '0' && rest[2] <= '9' {
				break
			}
			s.advance(len(p))
			return
		}
	}
	switch rest[0] {
	case '{':
		s.braces = append(s.braces, false)
	case '}':
		if len(s.braces) > 0 {
			s.braces = s.braces[:len(s.braces)-1]
		}
	case '(':
		control := false
		if n := len(s.toks); n > 0 && s.toks[n-1].kind == tokIdent {
			switch s.toks[n-1].text {
			case "if", "for", "while", "with":
				control = true
			}
		}
		s.parens = append(s.parens, control)
	case ')':
		s.closedControl = false
		if n := len(s.parens); n > 0 {
			s.closedControl = s.parens[n-1]
			s.parens = s.parens[:n-1]
		}
	}
	_, size := utf8.DecodeRuneInString(rest)
	s.advance(size)
}

// Words that take parentheses and a block but are not methods, as in if(a){.
var notMethods = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "catch": true, "with": true,
	"function": true, "return": true, "typeof": true, "void": true, "delete": true,
	"await": true, "new": true, "super": true, "import": true, "yield": true, "else": true,
	"do": true, "in": true, "of": true, "case": true, "throw": true, "instanceof": true,
}

// findScopes lists the functions in minified JavaScript: declarations and expressions,
// arrow functions and methods.
func findScopes(src string) scopes {
	toks := tokenize(src)
	match, parent := matchBrackets(toks)
	classes := map[int]nameRef{}
	var out scopes

	matched := func(i int) (int, bool) {
		if i < 0 || i >= len(match) || match[i] < 0 {
			return 0, false
		}
		return match[i], true
	}
	tok := func(i int) token {
		if i < 0 || i >= len(toks) {
			return token{kind: tokPunct, text: ""}
		}
		return toks[i]
	}
	ref := func(i int) nameRef { return nameRef{ok: true, at: toks[i].start, text: toks[i].text} }
	// assignedName is the name a function expression starting at i is given by what precedes
	// it: `name = function`, `name: () =>` in an object, or `x.name = ...`.
	assignedName := func(i int) nameRef {
		j := i - 1
		if tok(j).is(tokIdent, "async") {
			j--
		}
		switch {
		case tok(j).is(tokPunct, "=") && tok(j-1).kind == tokIdent:
			return ref(j - 1)
		case tok(j).is(tokPunct, ":") && (tok(j-1).kind == tokIdent || tok(j-1).kind == tokString) &&
			(tok(j-2).is(tokPunct, "{") || tok(j-2).is(tokPunct, ",")):
			if tok(j-1).kind == tokIdent {
				return ref(j - 1)
			}
		}
		return nameRef{}
	}

	for i, t := range toks {
		switch {
		case t.is(tokIdent, "class") && !tok(i-1).is(tokPunct, "."):
			j := i + 1
			name := assignedName(i)
			if tok(j).kind == tokIdent && tok(j).text != "extends" {
				name = ref(j)
				j++
			}
			for j < len(toks) && !tok(j).is(tokPunct, "{") {
				if m, ok := matched(j); ok && m > j {
					j = m
				}
				j++
			}
			if j < len(toks) {
				classes[j] = name
			}

		case t.is(tokIdent, "function") && !tok(i-1).is(tokPunct, "."):
			j := i + 1
			if tok(j).is(tokPunct, "*") {
				j++
			}
			name := assignedName(i)
			if tok(j).kind == tokIdent {
				name = ref(j)
				j++
			}
			if tok(j).is(tokPunct, "(") {
				if end, ok := matched(j); ok && tok(end+1).is(tokPunct, "{") {
					body := end + 1
					start := i
					if tok(i-1).is(tokIdent, "async") {
						start = i - 1
					}
					if close, ok := matched(body); ok {
						out = append(out, scope{start: toks[start].start, end: toks[close].end, name: name})
					}
				}
			}

		case t.is(tokPunct, "=>"):
			paramsStart := i - 1
			if tok(i-1).is(tokPunct, ")") {
				open, ok := matched(i - 1)
				if !ok {
					continue
				}
				paramsStart = open
			} else if tok(i-1).kind != tokIdent {
				continue
			}
			if tok(paramsStart-1).is(tokIdent, "async") {
				paramsStart--
			}
			end := arrowEnd(toks, match, i+1)
			if end < 0 {
				continue
			}
			out = append(out, scope{start: toks[paramsStart].start, end: toks[end].end, name: assignedName(paramsStart), arrow: true})

		case (t.kind == tokIdent || t.kind == tokString) && !notMethods[t.text] && tok(i+1).is(tokPunct, "("):
			end, ok := matched(i + 1)
			if !ok || !tok(end+1).is(tokPunct, "{") {
				continue
			}
			if !startsMember(tok(i - 1)) {
				continue
			}
			close, ok := matched(end + 1)
			if !ok {
				continue
			}
			s := scope{start: t.start, end: toks[close].end}
			if t.kind == tokIdent {
				s.name = ref(i)
			}
			if class, ok := classes[parent[i]]; ok && parent[i] >= 0 {
				s.class = class
			}
			out = append(out, s)
		}
	}
	return out
}

// startsMember tells whether what comes before a name can start a method: the brace or
// separator before a class or object member, or a modifier such as static or get.
func startsMember(prev token) bool {
	switch prev.kind {
	case tokPunct:
		switch prev.text {
		case "{", ",", ";", "}", "*":
			return true
		}
	case tokIdent:
		switch prev.text {
		case "static", "get", "set", "async":
			return true
		}
	}
	return false
}

// matchBrackets pairs every bracket with the one that closes it, both ways (-1 for others),
// and gives every token the index of the brace it is directly inside, or -1.
func matchBrackets(toks []token) (match, parent []int) {
	match = make([]int, len(toks))
	parent = make([]int, len(toks))
	for i := range match {
		match[i] = -1
	}
	var open []int
	braces := []int{-1}
	pairs := map[string]string{")": "(", "]": "[", "}": "{"}
	for i, t := range toks {
		parent[i] = braces[len(braces)-1]
		if t.kind != tokPunct {
			continue
		}
		switch t.text {
		case "(", "[", "{":
			open = append(open, i)
			if t.text == "{" {
				braces = append(braces, i)
			}
		case ")", "]", "}":
			if len(open) == 0 || toks[open[len(open)-1]].text != pairs[t.text] {
				continue
			}
			o := open[len(open)-1]
			open = open[:len(open)-1]
			match[o], match[i] = i, o
			if t.text == "}" && len(braces) > 1 {
				braces = braces[:len(braces)-1]
			}
		}
	}
	return match, parent
}

// arrowEnd is the index of the last token of an arrow function's body starting at i: its
// block, or an expression, which ends where a comma, semicolon or closing bracket at its own
// depth does.
func arrowEnd(toks []token, match []int, i int) int {
	if i >= len(toks) {
		return -1
	}
	if toks[i].is(tokPunct, "{") {
		return match[i]
	}
	last := -1
	for j := i; j < len(toks); j++ {
		t := toks[j]
		if t.kind == tokPunct {
			switch t.text {
			case ",", ";", ")", "]", "}":
				return last
			case "(", "[", "{":
				if match[j] < 0 {
					return last
				}
				j = match[j]
			}
		}
		last = j
	}
	return last
}
