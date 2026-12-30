package stacktrace

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/traceletsh/tracelet/internal/event"
)

var (
	pythonFrame = regexp.MustCompile(`^\s*File "(.+)", line (\d+), in (.+)$`)
	// pythonRepeated stands for frames left out of a recursion.
	pythonRepeated = regexp.MustCompile(`^\s*\[Previous line repeated \d+ more times?\]$`)
	// Lines that join one traceback of a chain to the next.
	pythonChain = []string{
		"The above exception was the direct cause of the following exception:",
		"During handling of the above exception, another exception occurred:",
	}
)

// parsePython reads a traceback as the traceback module prints it, chained exceptions included.
func parsePython(text string) []event.Exception {
	var out []event.Exception
	for _, block := range splitPythonChain(text) {
		if x, ok := pythonException(block); ok {
			out = append(out, x)
		}
	}
	return out
}

func splitPythonChain(text string) []string {
	var blocks []string
	var cur []string
	for _, line := range strings.Split(text, "\n") {
		chained := false
		for _, c := range pythonChain {
			if strings.TrimSpace(line) == c {
				chained = true
			}
		}
		if chained {
			blocks = append(blocks, strings.Join(cur, "\n"))
			cur = nil
			continue
		}
		cur = append(cur, line)
	}
	return append(blocks, strings.Join(cur, "\n"))
}

func pythonException(block string) (event.Exception, bool) {
	lines := strings.Split(strings.TrimSpace(block), "\n")
	var frames []event.Frame
	i := 0
	if i < len(lines) && strings.HasPrefix(lines[i], "Traceback (") {
		i++
	}
	for i < len(lines) {
		if pythonRepeated.MatchString(lines[i]) {
			i++
			continue
		}
		m := pythonFrame.FindStringSubmatch(lines[i])
		if m == nil {
			// Source lines and the markers under them belong to the frame above.
			if strings.HasPrefix(lines[i], "    ") && len(frames) > 0 {
				f := &frames[len(frames)-1]
				if code := strings.TrimSpace(lines[i]); f.ContextLine == "" && strings.Trim(code, "^~ ") != "" {
					f.ContextLine = code
				}
				i++
				continue
			}
			break
		}
		line, _ := strconv.Atoi(m[2])
		frames = append(frames, event.Frame{
			AbsPath: m[1], Filename: shortPath(m[1]), Function: m[3], Lineno: line,
		})
		i++
	}
	if i >= len(lines) {
		return event.Exception{}, false
	}
	typ, value := splitHeader(lines[i])
	if rest := strings.TrimSpace(strings.Join(lines[i+1:], "\n")); rest != "" {
		value = strings.TrimSpace(value + "\n" + rest)
	}
	return event.Exception{Type: typ, Value: value, Stacktrace: stack(frames)}, typ != "" || value != ""
}
