package logs

import (
	"strings"
	"unicode"
)

// Query is a log search: words the message must contain, and key:value terms a field or an
// attribute must equal. Quotes keep spaces in a word or a value: "card declined", plan:"pro max".
type Query struct {
	Words []string
	Terms []Term
}

type Term struct {
	Key   string
	Value string
}

func (q Query) Empty() bool { return len(q.Words) == 0 && len(q.Terms) == 0 }

// ParseQuery reads a search. A word ending in a colon, or with nothing after it, is a word.
func ParseQuery(s string) Query {
	var q Query
	for _, tok := range tokens(s) {
		if !tok.quoted {
			if key, value, ok := strings.Cut(tok.text, ":"); ok && key != "" && (value != "" || tok.valueQuoted) {
				q.Terms = append(q.Terms, Term{Key: key, Value: value})
				continue
			}
		}
		if tok.text != "" {
			q.Words = append(q.Words, tok.text)
		}
	}
	return q
}

type token struct {
	text string
	// quoted says the whole token was in quotes; valueQuoted that the part after a colon was.
	quoted, valueQuoted bool
}

func tokens(s string) []token {
	var (
		out  []token
		cur  strings.Builder
		tok  token
		open bool
		seen bool
	)
	flush := func() {
		if seen {
			tok.text = cur.String()
			out = append(out, tok)
		}
		cur.Reset()
		tok, seen = token{}, false
	}
	for _, r := range s {
		switch {
		case r == '"':
			if !open {
				if !seen {
					tok.quoted = true
				} else if strings.HasSuffix(cur.String(), ":") {
					tok.valueQuoted = true
				}
			}
			open, seen = !open, true
		case unicode.IsSpace(r) && !open:
			flush()
		default:
			cur.WriteRune(r)
			seen = true
		}
	}
	flush()
	return out
}
