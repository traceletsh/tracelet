package stacktrace

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/traceletsh/tracelet/internal/event"
)

// v8Frame is a frame as V8 prints it: "at fn (file:line:col)" or "at file:line:col", with
// "async " or "new " in front of the function at times.
var v8Frame = regexp.MustCompile(`^\s*at (?:(.+?) \()?(.+?):(\d+):(\d+)\)?$`)

// parseV8 reads error.stack as Node.js and Chromium print it.
func parseV8(text string) []event.Exception {
	lines := strings.Split(text, "\n")
	first := len(lines)
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "at ") {
			first = i
			break
		}
	}
	if first == 0 {
		return nil
	}
	typ, value := splitHeader(strings.TrimSpace(strings.Join(lines[:first], "\n")))
	var frames []event.Frame
	for _, line := range lines[first:] {
		m := v8Frame.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		path := strings.TrimPrefix(m[2], "file://")
		lineno, _ := strconv.Atoi(m[3])
		colno, _ := strconv.Atoi(m[4])
		f := event.Frame{
			AbsPath: path, Filename: shortPath(path), Function: strings.TrimPrefix(m[1], "async "),
			Lineno: lineno, Colno: colno,
		}
		if strings.HasPrefix(path, "node:") || strings.HasPrefix(path, "internal/") {
			f.InApp = boolPtr(false)
		}
		frames = append(frames, f)
	}
	return []event.Exception{{Type: typ, Value: value, Stacktrace: stack(reverse(frames))}}
}
