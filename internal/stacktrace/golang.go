package stacktrace

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/traceletsh/tracelet/internal/event"
)

var (
	goLocation = regexp.MustCompile(`^\t(.+):(\d+)(?: \+0x[0-9a-f]+)?$`)
	// Arguments after a function, "(0x4e4c..., {0x1...})" or "(...)".
	goArguments = regexp.MustCompile(`\([^()]*(?:\{[^{}]*\}[^()]*)*\)$`)
)

// goRecorders are the frames OpenTelemetry's Go SDK adds when it records the stack itself; they
// sit on top of every stack it takes.
const goRecorders = "go.opentelemetry.io/otel/"

// parseGo reads a goroutine's stack as runtime/debug.Stack prints it, which is what
// OpenTelemetry's Go SDK records. The SDK's own frames on top are left out.
func parseGo(text string) []event.Exception {
	lines := strings.Split(text, "\n")
	var frames []event.Frame
	for i := 0; i+1 < len(lines); i++ {
		fn := strings.TrimSpace(lines[i])
		loc := goLocation.FindStringSubmatch(lines[i+1])
		if fn == "" || strings.HasPrefix(lines[i], "\t") || loc == nil {
			continue
		}
		i++
		if c, ok := strings.CutPrefix(fn, "created by "); ok {
			fn, _, _ = strings.Cut(c, " in goroutine ")
		}
		fn = goArguments.ReplaceAllString(fn, "")
		line, _ := strconv.Atoi(loc[2])
		pkg, name := splitGoFunction(fn)
		frames = append(frames, event.Frame{
			AbsPath: loc[1], Filename: shortPath(loc[1]), Module: pkg, Function: name, Lineno: line,
			InApp: boolPtr(goInApp(pkg, loc[1])),
		})
	}
	for len(frames) > 0 && strings.HasPrefix(frames[0].Module, goRecorders) {
		frames = frames[1:]
	}
	if len(frames) == 0 {
		return nil
	}
	return []event.Exception{{Stacktrace: stack(reverse(frames))}}
}

// splitGoFunction splits "github.com/a/b.(*T).M" into its package path and the rest.
func splitGoFunction(fn string) (pkg, name string) {
	slash := strings.LastIndex(fn, "/")
	dot := strings.Index(fn[slash+1:], ".")
	if dot < 0 {
		return "", fn
	}
	return fn[:slash+1+dot], fn[slash+2+dot:]
}

// goStd are the standard library's top-level packages. A module path may lack a domain too, as
// in "module shop", so a path without a dot is not enough to tell them apart.
var goStd = map[string]bool{
	"archive": true, "bufio": true, "builtin": true, "bytes": true, "cmp": true, "compress": true,
	"container": true, "context": true, "crypto": true, "database": true, "debug": true,
	"embed": true, "encoding": true, "errors": true, "expvar": true, "flag": true, "fmt": true,
	"go": true, "hash": true, "html": true, "image": true, "index": true, "internal": true,
	"io": true, "iter": true, "log": true, "maps": true, "math": true, "mime": true, "net": true,
	"os": true, "path": true, "plugin": true, "reflect": true, "regexp": true, "runtime": true,
	"slices": true, "sort": true, "strconv": true, "strings": true, "structs": true, "sync": true,
	"syscall": true, "testing": true, "text": true, "time": true, "unicode": true, "unique": true,
	"unsafe": true, "vendor": true, "weak": true,
}

// goInApp tells the application's packages from the standard library's and from dependencies
// in the module cache or a vendor directory.
func goInApp(pkg, path string) bool {
	if pkg == "" {
		return false
	}
	first, _, _ := strings.Cut(pkg, "/")
	if goStd[first] {
		return false
	}
	return !strings.Contains(path, "/pkg/mod/") && !strings.Contains(path, "/vendor/")
}
