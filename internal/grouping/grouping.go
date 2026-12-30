// Package grouping decides which issue an event belongs to. Events with the same hash are the
// same issue. It also derives what an issue is called: its title and culprit.
package grouping

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"

	"github.com/traceletsh/tracelet/internal/event"
)

// Version changes whenever the hash of an existing kind of event would change. Issues record
// the version that created them, so a new algorithm can map old hashes to their issues instead
// of splitting them.
const Version = 1

const (
	maxGroupingFrames = 50
	maxTitleLength    = 200
)

type Type string

const (
	// TypeError is an event with an exception.
	TypeError Type = "error"
	// TypeDefault is anything else, such as a captured message.
	TypeDefault Type = "default"
)

type Result struct {
	Hash string
	// Components are the inputs to the hash, readable, to show why events were grouped.
	Components []string
	Type       Type
	Title      string
	// Culprit is where the problem happened: the function nearest the error, else the
	// transaction.
	Culprit  string
	Metadata Metadata
}

// Metadata is what the issue list shows about the main exception.
type Metadata struct {
	Type     string `json:"type,omitempty"`
	Value    string `json:"value,omitempty"`
	Filename string `json:"filename,omitempty"`
	Function string `json:"function,omitempty"`
}

// Group computes the issue hash, title and culprit of an event. It marks frames the SDK left
// unclassified as in-app or not, so the stored event agrees with how it was grouped.
func Group(e *event.Event) Result {
	MarkInApp(e)
	full := e
	if e.RootCause && len(e.Exceptions) > 1 {
		cause := *e
		cause.Exceptions = e.Exceptions[:1]
		e = &cause
	}
	r := Result{Type: eventType(e)}
	r.Components = defaultComponents(e)
	if len(e.Fingerprint) > 0 {
		r.Components = fingerprintComponents(e, r.Components)
	}
	r.Hash = hash(r.Components)
	r.Title, r.Metadata = title(e, r.Type)
	culprit := culpritFrame(e)
	if culprit == nil && full != e {
		// A root cause without a stack happened where the nearest exception wrapping it was raised.
		for _, x := range full.Exceptions[1:] {
			if x.Stacktrace != nil && len(x.Stacktrace.Frames) > 0 {
				culprit = culpritFrame(&event.Event{Exceptions: []event.Exception{x}})
				break
			}
		}
	}
	if culprit != nil {
		r.Culprit = describeFrame(*culprit)
		r.Metadata.Filename = firstNonEmpty(culprit.Filename, culprit.AbsPath, culprit.Module)
		r.Metadata.Function = culprit.Function
	} else {
		r.Culprit = e.Transaction
	}
	return r
}

func hash(components []string) string {
	h := sha256.New()
	h.Write([]byte("v" + strconv.Itoa(Version)))
	for _, c := range components {
		h.Write([]byte{0})
		h.Write([]byte(c))
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

func eventType(e *event.Event) Type {
	for _, x := range e.Exceptions {
		if !synthetic(x) {
			return TypeError
		}
	}
	return TypeDefault
}

func synthetic(x event.Exception) bool { return x.Mechanism != nil && x.Mechanism.Synthetic }

// defaultComponents follows the strongest signal the event has: exceptions, else a stack
// trace with application frames, else the message.
func defaultComponents(e *event.Event) []string {
	if c := exceptionComponents(e); len(c) > 0 {
		return c
	}
	if e.Stacktrace != nil && hasInApp(e.Stacktrace.Frames) {
		if c := frameComponents(e.Stacktrace.Frames, true); len(c) > 0 {
			return append([]string{"stacktrace"}, c...)
		}
	}
	if e.MessageTemplate != "" {
		return []string{"message:" + e.MessageTemplate}
	}
	if e.Message != "" {
		return []string{"message:" + NormalizeMessage(e.Message)}
	}
	return []string{"fallback"}
}

// exceptionComponents uses every exception in the chain: its type, and its frames. Only the
// application's frames count when the chain has any, so library upgrades do not split issues.
// An exception without frames counts by type and normalized value instead.
func exceptionComponents(e *event.Event) []string {
	inAppOnly := false
	for _, x := range e.Exceptions {
		if x.Stacktrace != nil && hasInApp(x.Stacktrace.Frames) {
			inAppOnly = true
			break
		}
	}
	var out []string
	for _, x := range e.Exceptions {
		var c []string
		if x.Type != "" && !synthetic(x) {
			c = append(c, "type:"+x.Type)
		}
		var frames []string
		if x.Stacktrace != nil {
			frames = frameComponents(x.Stacktrace.Frames, inAppOnly)
		}
		if len(frames) == 0 && x.Value != "" {
			c = append(c, "value:"+NormalizeMessage(x.Value))
		}
		out = append(out, c...)
		out = append(out, frames...)
	}
	if len(out) > 0 {
		out = append([]string{"exception"}, out...)
	}
	return out
}

func frameComponents(frames []event.Frame, inAppOnly bool) []string {
	var out []string
	for _, f := range frames {
		if inAppOnly && !f.IsInApp() {
			continue
		}
		if k := frameKey(f); k != "" {
			out = append(out, "frame:"+k)
		}
	}
	if len(out) > maxGroupingFrames {
		out = out[len(out)-maxGroupingFrames:]
	}
	return out
}

func hasInApp(frames []event.Frame) bool {
	for _, f := range frames {
		if f.IsInApp() {
			return true
		}
	}
	return false
}

var fingerprintVariable = regexp.MustCompile(`^\{\{\s*([\w.]+)\s*\}\}$`)

// fingerprintComponents expands the client's fingerprint. "{{ default }}" stands for the
// default grouping, so a client can split an issue further without replacing it.
func fingerprintComponents(e *event.Event, defaults []string) []string {
	out := []string{"fingerprint"}
	for _, part := range e.Fingerprint {
		m := fingerprintVariable.FindStringSubmatch(part)
		if m == nil {
			out = append(out, "value:"+part)
			continue
		}
		switch strings.ToLower(m[1]) {
		case "default":
			out = append(out, defaults...)
		case "transaction":
			out = append(out, "transaction:"+e.Transaction)
		case "type", "error.type":
			out = append(out, "type:"+mainException(e).Type)
		case "value", "error.value":
			out = append(out, "value:"+mainException(e).Value)
		case "message":
			out = append(out, "message:"+e.Message)
		case "level":
			out = append(out, "level:"+string(e.Level))
		case "logger":
			out = append(out, "logger:"+e.Logger)
		default:
			out = append(out, "value:"+part)
		}
	}
	return out
}

// mainException is the exception that was raised: the last in the chain.
func mainException(e *event.Event) event.Exception {
	if len(e.Exceptions) == 0 {
		return event.Exception{}
	}
	return e.Exceptions[len(e.Exceptions)-1]
}

func title(e *event.Event, t Type) (string, Metadata) {
	if t == TypeError {
		x := mainException(e)
		value := firstLine(x.Value)
		md := Metadata{Type: x.Type, Value: value}
		switch {
		case x.Type == "":
			return shorten(firstNonEmpty(value, "<unknown error>")), md
		case value == "":
			return shorten(x.Type), md
		}
		return shorten(x.Type + ": " + value), md
	}
	msg := firstLine(firstNonEmpty(e.Message, mainException(e).Value))
	return shorten(firstNonEmpty(msg, "<unlabeled event>")), Metadata{Value: msg}
}

// culpritFrame is the frame nearest the error in the application's code, else the frame
// nearest the error.
func culpritFrame(e *event.Event) *event.Frame {
	var st *event.Stacktrace
	for i := len(e.Exceptions) - 1; i >= 0; i-- {
		if s := e.Exceptions[i].Stacktrace; s != nil && len(s.Frames) > 0 {
			st = s
			break
		}
	}
	if st == nil {
		st = e.Stacktrace
	}
	if st == nil || len(st.Frames) == 0 {
		return nil
	}
	for i := len(st.Frames) - 1; i >= 0; i-- {
		if st.Frames[i].IsInApp() {
			return &st.Frames[i]
		}
	}
	return &st.Frames[len(st.Frames)-1]
}

func describeFrame(f event.Frame) string {
	where := firstNonEmpty(f.Module, f.Filename, f.AbsPath)
	switch {
	case where == "":
		return f.Function
	case f.Function == "":
		return where
	}
	return shorten(where + " in " + f.Function)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}

func shorten(s string) string {
	if len(s) <= maxTitleLength {
		return s
	}
	cut := maxTitleLength
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + "…"
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
