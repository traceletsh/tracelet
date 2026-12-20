package grouping

import "regexp"

type messageParam struct {
	re          *regexp.Regexp
	placeholder string
	// skip, when set, leaves some matches alone.
	skip func(match string) bool
}

// Values that differ between occurrences of the same problem, replaced in this order: earlier
// patterns would otherwise be cut apart by later ones, such as a UUID by the number pattern.
var messageParams = []messageParam{
	{re: regexp.MustCompile(`(?i)\b[0-9a-f]{8}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{12}\b`), placeholder: "<uuid>"},
	{re: regexp.MustCompile(`[\w.+-]+@[\w-]+(?:\.[\w-]+)+`), placeholder: "<email>"},
	{re: regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2}(?:[.,]\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?)?\b`), placeholder: "<date>"},
	{re: regexp.MustCompile(`\b\d{1,2}:\d{2}:\d{2}(?:[.,]\d+)?\b`), placeholder: "<time>"},
	{re: regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?\b`), placeholder: "<ip>"},
	{re: regexp.MustCompile(`(?i)\b0x[0-9a-f]+\b`), placeholder: "<hex>"},
	// Hashes and object ids: hex runs of 8 or more with at least one digit, so plain words
	// such as "deadbeef" and plain numbers are left to the rules that fit them.
	{
		re:          regexp.MustCompile(`(?i)\b[0-9a-f]{8,}\b`),
		placeholder: "<hex>",
		skip:        func(m string) bool { return isDigits(m) || !hasDigit(m) },
	},
	// Numbers need a boundary only in front, so units stay ("3s" becomes "<int>s") while digits
	// inside words ("http2", "utf8") are left alone.
	{re: regexp.MustCompile(`\b\d+\.\d+`), placeholder: "<float>"},
	{re: regexp.MustCompile(`\b\d+`), placeholder: "<int>"},
}

// NormalizeMessage replaces the parts of a message that vary between occurrences of the same
// problem (ids, numbers, emails, dates, addresses) with placeholders, so that "User 41 not
// found" and "User 97 not found" group together. Quoted strings are kept: they often name
// the thing that went wrong, like the missing key in KeyError: 'email'.
func NormalizeMessage(s string) string {
	for _, p := range messageParams {
		if p.skip == nil {
			s = p.re.ReplaceAllString(s, p.placeholder)
			continue
		}
		s = p.re.ReplaceAllStringFunc(s, func(m string) string {
			if p.skip(m) {
				return m
			}
			return p.placeholder
		})
	}
	return s
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func hasDigit(s string) bool {
	for _, c := range s {
		if c >= '0' && c <= '9' {
			return true
		}
	}
	return false
}
