package event

import (
	"strings"
	"unicode/utf8"
)

// Tag keys and values follow Sentry's rules: keys of up to MaxTagKeyLength letters, digits
// and _ . : -, values of up to MaxTagValueLength characters on one line. Longer values are
// cut; other tags are kept on the event but not indexed, so an odd SDK cannot bloat the index.
const (
	MaxTagKeyLength   = 32
	MaxTagValueLength = 200
)

// IndexedTags are the tags issues are filtered and broken down by: the event's own tags, plus
// fields every event may carry under the names Sentry gives them, such as browser, os and
// handled. Environment and release are left out; they have places of their own.
func (e *Event) IndexedTags() map[string]string {
	out := map[string]string{}
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" && validTagKey(k) && !strings.ContainsAny(v, "\r\n") {
			out[k] = truncate(v)
		}
	}
	set("level", string(e.Level))
	set("logger", e.Logger)
	set("server_name", e.ServerName)
	set("transaction", e.Transaction)
	if e.Request != nil {
		set("url", e.Request.URL)
	}
	set("user", e.User.Key())
	for _, c := range []struct{ context, tag, name string }{
		{"browser", "browser", "name"},
		{"os", "os", "name"},
		{"runtime", "runtime", "name"},
		{"device", "device", "family"},
	} {
		fields, _ := e.Contexts[c.context].(map[string]any)
		name, _ := fields[c.name].(string)
		if c.context == "device" {
			if model, _ := fields["model"].(string); model != "" {
				set("device", model)
			}
			set("device.family", name)
			continue
		}
		version, _ := fields["version"].(string)
		set(c.tag+".name", name)
		if name != "" {
			set(c.tag, strings.TrimSpace(name+" "+version))
		}
	}
	if m := e.mechanism(); m != nil {
		set("mechanism", m.Type)
		if m.Handled != nil {
			set("handled", map[bool]string{true: "yes", false: "no"}[*m.Handled])
		}
	}
	for k, v := range e.Tags {
		// Environment and release have places of their own, which a tag must not shadow.
		if k != "environment" && k != "release" {
			set(k, v)
		}
	}
	return out
}

// mechanism is how the raised exception was captured; it is the last of the chain.
func (e *Event) mechanism() *Mechanism {
	if len(e.Exceptions) == 0 {
		return nil
	}
	return e.Exceptions[len(e.Exceptions)-1].Mechanism
}

func validTagKey(k string) bool {
	if k == "" || len(k) > MaxTagKeyLength {
		return false
	}
	for _, c := range k {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.ContainsRune("_.:-", c):
		default:
			return false
		}
	}
	return true
}

func truncate(s string) string {
	if utf8.RuneCountInString(s) <= MaxTagValueLength {
		return s
	}
	return string([]rune(s)[:MaxTagValueLength])
}
