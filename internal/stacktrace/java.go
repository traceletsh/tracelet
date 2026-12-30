package stacktrace

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/traceletsh/tracelet/internal/event"
)

// javaFrame is "at [loader/][module@version/]pkg.Class.method(File.java:12)".
var javaFrame = regexp.MustCompile(`^\s*at (?:\S+/)?([^\s/(]+)\.([^\s.(]+)\(([^)]*)\)$`)

// Packages of the JDK and of widely used libraries and frameworks. Their frames are marked as
// not the application's, since Java stacks do not say where a class came from.
var javaLibraries = []string{
	"java.", "javax.", "jakarta.", "jdk.", "sun.", "com.sun.", "kotlin.", "kotlinx.", "scala.",
	"org.springframework.", "org.apache.", "org.eclipse.", "org.hibernate.", "org.junit.",
	"org.slf4j.", "ch.qos.logback.", "io.netty.", "io.grpc.", "io.opentelemetry.", "io.micrometer.",
	"io.undertow.", "io.vertx.", "io.quarkus.", "io.micronaut.", "reactor.", "com.fasterxml.",
	"com.google.", "com.zaxxer.", "okhttp3.", "okio.", "retrofit2.", "feign.", "net.bytebuddy.",
}

// parseJava reads Throwable.printStackTrace output: the exception, its frames, then each cause
// after "Caused by:". Suppressed exceptions are left out.
func parseJava(text string) []event.Exception {
	var chain []event.Exception
	var cur *event.Exception
	suppressed := false
	// Causes of the raised exception print at its indent; a suppressed exception's causes print
	// deeper and belong to the suppressed one.
	indent := -1
	finish := func() {
		if cur != nil {
			cur.Stacktrace = stack(reverse(cur.Stacktrace.Frames))
			chain = append(chain, *cur)
		}
	}
	for i, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		depth := len(line) - len(strings.TrimLeft(line, " \t"))
		if i == 0 {
			indent = depth
		}
		switch {
		case i == 0 || (strings.HasPrefix(trimmed, "Caused by: ") && depth <= indent):
			finish()
			typ, value := splitHeader(strings.TrimPrefix(trimmed, "Caused by: "))
			cur = &event.Exception{Type: strings.ReplaceAll(typ, "$", "."), Value: value, Stacktrace: &event.Stacktrace{}}
			suppressed = false
		case strings.HasPrefix(trimmed, "Suppressed: "), strings.HasPrefix(trimmed, "Caused by: "):
			suppressed = true
		case suppressed || cur == nil:
		case strings.HasPrefix(trimmed, "at "):
			if f, ok := javaStackFrame(trimmed); ok {
				cur.Stacktrace.Frames = append(cur.Stacktrace.Frames, f)
			}
		case strings.HasPrefix(trimmed, "..."):
		default:
			// A message that spans lines.
			if len(cur.Stacktrace.Frames) == 0 {
				cur.Value = strings.TrimSpace(cur.Value + "\n" + trimmed)
			}
		}
	}
	finish()
	// Printed raised first, causes after; events keep the first cause first.
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

func javaStackFrame(line string) (event.Frame, bool) {
	m := javaFrame.FindStringSubmatch(line)
	if m == nil {
		return event.Frame{}, false
	}
	f := event.Frame{Module: m[1], Function: m[2]}
	file, num, _ := strings.Cut(m[3], ":")
	if file != "Native Method" && file != "Unknown Source" {
		f.Filename = file
	}
	f.Lineno, _ = strconv.Atoi(num)
	for _, p := range javaLibraries {
		if strings.HasPrefix(f.Module, p) {
			f.InApp = boolPtr(false)
			break
		}
	}
	if f.InApp == nil {
		f.InApp = boolPtr(true)
	}
	return f, true
}
