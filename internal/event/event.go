// Package event is Tracelet's own model of an error or message event. Every intake protocol
// converts what it receives into an Event, so grouping, storage and the UI deal with one shape.
package event

import "time"

type Level string

const (
	LevelFatal   Level = "fatal"
	LevelError   Level = "error"
	LevelWarning Level = "warning"
	LevelInfo    Level = "info"
	LevelDebug   Level = "debug"
)

type Source string

const (
	SourceSentry Source = "sentry"
	SourceOTLP   Source = "otlp"
	// SourceMonitor marks the events Tracelet raises itself when a cron job fails.
	SourceMonitor Source = "monitor"
	// SourceUptime marks the events Tracelet raises itself when an uptime check fails.
	SourceUptime Source = "uptime"
)

// The platforms Tracelet treats differently. An event may name any other.
const (
	PlatformJavaScript = "javascript"
	PlatformNode       = "node"
	PlatformPython     = "python"
	PlatformGo         = "go"
	PlatformJava       = "java"
	PlatformOther      = "other"
)

type Event struct {
	EventID   string    `json:"event_id"`
	ProjectID int64     `json:"project_id"`
	Timestamp time.Time `json:"timestamp"`
	Received  time.Time `json:"received"`
	Source    Source    `json:"source"`
	Platform  string    `json:"platform"`
	Level     Level     `json:"level"`
	Logger    string    `json:"logger,omitempty"`
	// Message is the formatted message; MessageTemplate is the same message before its
	// parameters were filled in, when the SDK sent it, which groups better.
	Message         string `json:"message,omitempty"`
	MessageTemplate string `json:"message_template,omitempty"`
	// Exceptions are ordered as Sentry sends them: the exception that was raised comes last,
	// the ones that caused it before.
	Exceptions []Exception `json:"exceptions,omitempty"`
	// RootCause names and groups the event by its first exception, what went wrong, instead of
	// the whole chain, so wrapping an error elsewhere does not split its issue.
	RootCause bool `json:"root_cause,omitempty"`
	// Stacktrace is a stack captured without an exception, such as a message logged with
	// attach_stacktrace or the crashing thread of a native crash.
	Stacktrace *Stacktrace `json:"stacktrace,omitempty"`
	Release    string      `json:"release,omitempty"`
	// Dist tells apart builds of one release, such as for different devices.
	Dist        string            `json:"dist,omitempty"`
	Environment string            `json:"environment,omitempty"`
	ServerName  string            `json:"server_name,omitempty"`
	Transaction string            `json:"transaction,omitempty"`
	User        *User             `json:"user,omitempty"`
	Tags        map[string]string `json:"tags,omitempty"`
	Contexts    map[string]any    `json:"contexts,omitempty"`
	Request     *Request          `json:"request,omitempty"`
	Breadcrumbs []Breadcrumb      `json:"breadcrumbs,omitempty"`
	// Fingerprint is the grouping the client asked for, in place of the default.
	Fingerprint []FingerprintPart `json:"fingerprint,omitempty"`
	TraceID     string            `json:"trace_id,omitempty"`
	SpanID      string            `json:"span_id,omitempty"`
	SDK         *SDK              `json:"sdk,omitempty"`
	Modules     map[string]string `json:"modules,omitempty"`
	Extra       map[string]any    `json:"extra,omitempty"`
	// DebugImages name the build of each loaded file, so its source map can be found even
	// when the file was renamed or served from elsewhere.
	DebugImages []DebugImage `json:"debug_images,omitempty"`
}

type DebugImage struct {
	Type string `json:"type"`
	// CodeFile is the path or URL frames give for the file.
	CodeFile string `json:"code_file"`
	DebugID  string `json:"debug_id"`
}

type Exception struct {
	Type       string      `json:"type,omitempty"`
	Value      string      `json:"value,omitempty"`
	Module     string      `json:"module,omitempty"`
	Mechanism  *Mechanism  `json:"mechanism,omitempty"`
	Stacktrace *Stacktrace `json:"stacktrace,omitempty"`
}

type Mechanism struct {
	Type    string `json:"type,omitempty"`
	Handled *bool  `json:"handled,omitempty"`
	// Synthetic exceptions were made up by the SDK to carry a stack trace, so their type and
	// value say nothing about the error.
	Synthetic bool `json:"synthetic,omitempty"`
}

type Stacktrace struct {
	// Frames are ordered oldest call first, so the frame that raised comes last.
	Frames []Frame `json:"frames"`
	// RawFrames are the frames as they came in, kept when source maps changed some.
	RawFrames []Frame `json:"raw_frames,omitempty"`
}

type Frame struct {
	Filename    string         `json:"filename,omitempty"`
	AbsPath     string         `json:"abs_path,omitempty"`
	Module      string         `json:"module,omitempty"`
	Function    string         `json:"function,omitempty"`
	Package     string         `json:"package,omitempty"`
	Lineno      int            `json:"lineno,omitempty"`
	Colno       int            `json:"colno,omitempty"`
	InApp       *bool          `json:"in_app,omitempty"`
	ContextLine string         `json:"context_line,omitempty"`
	PreContext  []string       `json:"pre_context,omitempty"`
	PostContext []string       `json:"post_context,omitempty"`
	Vars        map[string]any `json:"vars,omitempty"`
	// SourceMap tells whether a source map mapped the frame back to its source, for frames
	// one was looked up for.
	SourceMap *FrameSourceMap `json:"source_map,omitempty"`
}

type SourceMapStatus string

const (
	SourceMapResolved SourceMapStatus = "resolved"
	// SourceMapNotFound: no uploaded file has the frame's debug ID, or its release and URL.
	SourceMapNotFound SourceMapStatus = "not_found"
	// SourceMapMissing: the minified file was uploaded, but not its source map.
	SourceMapMissing SourceMapStatus = "map_missing"
	SourceMapInvalid SourceMapStatus = "map_invalid"
	// SourceMapNoMapping: the source map does not cover the frame's line and column.
	SourceMapNoMapping SourceMapStatus = "no_mapping"
	// SourceMapNoLocation: the frame has no line or column to look up.
	SourceMapNoLocation SourceMapStatus = "no_location"
	// SourceMapError: the uploaded files could not be read when the event was processed.
	SourceMapError SourceMapStatus = "error"
)

type FrameSourceMap struct {
	Status SourceMapStatus `json:"status"`
	// URL is the source map's, as uploaded, when one was found.
	URL string `json:"url,omitempty"`
}

// IsInApp reports whether the frame is the application's own code; frames nobody classified
// count as library code.
func (f Frame) IsInApp() bool { return f.InApp != nil && *f.InApp }

type User struct {
	ID        string         `json:"id,omitempty"`
	Email     string         `json:"email,omitempty"`
	Username  string         `json:"username,omitempty"`
	Name      string         `json:"name,omitempty"`
	IPAddress string         `json:"ip_address,omitempty"`
	Segment   string         `json:"segment,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
}

// Key identifies the user for counting affected users: the first of ID, email, username and
// IP address that is set, prefixed with its kind. It is empty for anonymous events.
func (u *User) Key() string {
	switch {
	case u == nil:
		return ""
	case u.ID != "":
		return "id:" + u.ID
	case u.Email != "":
		return "email:" + u.Email
	case u.Username != "":
		return "username:" + u.Username
	case u.IPAddress != "":
		return "ip:" + u.IPAddress
	}
	return ""
}

type Request struct {
	URL         string            `json:"url,omitempty"`
	Method      string            `json:"method,omitempty"`
	QueryString string            `json:"query_string,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Cookies     string            `json:"cookies,omitempty"`
	Data        any               `json:"data,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
}

type Breadcrumb struct {
	Timestamp time.Time      `json:"timestamp"`
	Type      string         `json:"type,omitempty"`
	Category  string         `json:"category,omitempty"`
	Message   string         `json:"message,omitempty"`
	Level     Level          `json:"level,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
}

type SDK struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}
