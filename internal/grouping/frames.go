package grouping

import (
	"regexp"
	"strings"

	"github.com/tracelet-sh/tracelet/internal/event"
)

// Paths and modules that belong to libraries, runtimes or the standard library. They decide
// in_app only for frames the SDK did not classify.
var (
	libraryPathParts = []string{
		"/node_modules/", "/site-packages/", "/dist-packages/", "/vendor/", "/pkg/mod/",
		"/lib/python", "/usr/lib/", "/usr/local/lib/", "/usr/local/go/src/", "/system/library/",
		"<frozen ",
	}
	libraryPathPrefixes = []string{"node:", "internal/", "node_modules/", "<anonymous>", "native"}
	libraryModules      = []string{"java.", "javax.", "jdk.", "sun.", "kotlin.", "kotlinx.", "android.", "dalvik."}
)

// MarkInApp sets in_app on every frame the SDK left unclassified, using where the code lives.
func MarkInApp(e *event.Event) {
	for _, st := range stacktraces(e) {
		for i := range st.Frames {
			f := &st.Frames[i]
			if f.InApp == nil {
				inApp := guessInApp(*f)
				f.InApp = &inApp
			}
		}
	}
}

func guessInApp(f event.Frame) bool {
	path := strings.ToLower(f.AbsPath)
	if path == "" {
		path = strings.ToLower(f.Filename)
	}
	if path == "" && f.Module == "" {
		return false
	}
	for _, p := range libraryPathParts {
		if strings.Contains(path, p) {
			return false
		}
	}
	for _, p := range libraryPathPrefixes {
		if strings.HasPrefix(path, p) {
			return false
		}
	}
	for _, p := range libraryModules {
		if strings.HasPrefix(f.Module, p) {
			return false
		}
	}
	return true
}

func stacktraces(e *event.Event) []*event.Stacktrace {
	var out []*event.Stacktrace
	for i := range e.Exceptions {
		if st := e.Exceptions[i].Stacktrace; st != nil {
			out = append(out, st)
		}
	}
	if e.Stacktrace != nil {
		out = append(out, e.Stacktrace)
	}
	return out
}

var (
	// Generated parts of function names that change between builds or with unrelated edits:
	// memory addresses, Java lambda and proxy classes, numbered Go closures.
	functionNoise = []struct {
		re   *regexp.Regexp
		with string
	}{
		{regexp.MustCompile(`\$\$Lambda(?:\$\d+)?(?:/0x[0-9a-fA-F]+)?`), "$$$$Lambda"},
		{regexp.MustCompile(`\$\$(EnhancerBy\w+?|FastClassBy\w+?|SpringCGLIB)\$\$[0-9a-fA-F]+`), "$$$$$1"},
		{regexp.MustCompile(`0x[0-9a-fA-F]+`), "0x"},
		{regexp.MustCompile(`\b(func|gowrap)\d+\b`), "$1"},
	}

	urlPrefix = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://[^/]*`)
	// Content hashes that bundlers add to file names, like app.3f9a1c2b.js or chunk-5d2e7a91.js.
	fileHash = regexp.MustCompile(`([.-])[0-9a-fA-F]{8,}(\.)`)
)

func normalizeFunction(fn string) string {
	for _, n := range functionNoise {
		fn = n.re.ReplaceAllString(fn, n.with)
	}
	return fn
}

// normalizeFilename keeps the part of a path that is the same wherever the code is deployed or
// however it is served: no URL host, query or bundle hash, and library paths from the library.
func normalizeFilename(path string) string {
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	path = urlPrefix.ReplaceAllString(path, "")
	path = strings.TrimLeft(path, "/")
	path = strings.TrimPrefix(path, "./")
	for _, marker := range []string{"node_modules/", "site-packages/", "dist-packages/"} {
		if i := strings.LastIndex(path, marker); i >= 0 {
			path = path[i:]
			break
		}
	}
	return fileHash.ReplaceAllString(path, "$1<hash>$2")
}

// frameKey is what a frame contributes to grouping: where the code is (module, else file name)
// and the function. Line numbers are left out so unrelated edits above the line do not split
// an issue.
func frameKey(f event.Frame) string {
	where := f.Module
	if where == "" {
		where = normalizeFilename(f.Filename)
	}
	if where == "" {
		where = normalizeFilename(f.AbsPath)
	}
	fn := normalizeFunction(f.Function)
	switch {
	case where == "" && fn == "":
		return ""
	case where == "":
		return fn
	case fn == "":
		return where
	}
	return where + " " + fn
}
