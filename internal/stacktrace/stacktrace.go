// Package stacktrace reads stack traces that arrive as text, such as OpenTelemetry's
// exception.stacktrace, into exceptions with frames, so they group and show like the structured
// stacks SDKs send.
package stacktrace

import (
	"strings"

	"github.com/traceletsh/tracelet/internal/event"
)

// Language names the runtime that printed a stack trace.
type Language string

const (
	Python     Language = "python"
	JavaScript Language = "javascript"
	Java       Language = "java"
	Go         Language = "go"
)

// LanguageOf maps OpenTelemetry's telemetry.sdk.language to the format its stacks are in.
func LanguageOf(sdkLanguage string) Language {
	switch strings.ToLower(sdkLanguage) {
	case "python":
		return Python
	case "nodejs", "webjs", "javascript":
		return JavaScript
	case "java", "kotlin":
		return Java
	case "go":
		return Go
	}
	return ""
}

// Parse reads a stack trace into its chain of exceptions, ordered as events keep them: the
// first cause first, the exception that was raised last. lang picks the format; when it is
// unknown, the text decides. It returns nil when the text is in no format it knows.
func Parse(lang Language, text string) []event.Exception {
	text = strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n")
	if text == "" {
		return nil
	}
	if lang == "" {
		lang = detect(text)
	}
	var out []event.Exception
	switch lang {
	case Python:
		out = parsePython(text)
	case JavaScript:
		out = parseV8(text)
	case Java:
		out = parseJava(text)
	case Go:
		out = parseGo(text)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func detect(text string) Language {
	switch {
	case strings.HasPrefix(text, "Traceback (most recent call last)"):
		return Python
	case strings.HasPrefix(text, "goroutine "):
		return Go
	case strings.Contains(text, "\n\tat "):
		return Java
	case strings.Contains(text, "\n    at "):
		return JavaScript
	}
	return ""
}

// shortPath is the part of a path that stays the same wherever the code is deployed: from the
// package directory for installed libraries, else the file and its directory.
func shortPath(path string) string {
	for _, marker := range []string{"/site-packages/", "/dist-packages/", "/node_modules/", "/pkg/mod/"} {
		if i := strings.LastIndex(path, marker); i >= 0 {
			return path[i+1:]
		}
	}
	if strings.Contains(path, "://") || !strings.Contains(path, "/") {
		return path
	}
	parts := strings.Split(strings.TrimRight(path, "/"), "/")
	if len(parts) > 2 {
		parts = parts[len(parts)-2:]
	}
	return strings.Join(parts, "/")
}

// reverse turns frames listed newest first, as most runtimes print them, into the oldest-first
// order events keep.
func reverse(frames []event.Frame) []event.Frame {
	for i, j := 0, len(frames)-1; i < j; i, j = i+1, j-1 {
		frames[i], frames[j] = frames[j], frames[i]
	}
	return frames
}

func stack(frames []event.Frame) *event.Stacktrace {
	if len(frames) == 0 {
		return nil
	}
	return &event.Stacktrace{Frames: frames}
}

// splitHeader splits "Type: message" as the first line of an exception prints it.
func splitHeader(s string) (typ, value string) {
	head, rest, found := strings.Cut(s, ": ")
	if !found {
		if strings.HasSuffix(s, ":") {
			return strings.TrimSuffix(s, ":"), ""
		}
		if strings.ContainsAny(s, " \t") {
			return "", s
		}
		return s, ""
	}
	if strings.ContainsAny(head, " \t") {
		return "", s
	}
	return head, rest
}

func boolPtr(b bool) *bool { return &b }
