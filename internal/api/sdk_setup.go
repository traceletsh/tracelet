package api

import (
	"net/http"
	"slices"

	"github.com/traceletsh/tracelet/internal/dsn"
	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/store"
)

// sdkSetup returns how to set up a Sentry SDK for each platform, with the project's DSN filled
// in, its own platform first.
func (a *API) sdkSetup(w http.ResponseWriter, r *http.Request, _ store.Membership, p store.Project) error {
	keys, err := a.store.ProjectKeys(r.Context(), p.ID)
	if err != nil {
		return err
	}
	dsnValue := "<your DSN>"
	for _, k := range keys {
		if k.Active {
			dsnValue = dsn.Build(a.ingestURL, k.PublicKey, k.ProjectID)
			break
		}
	}
	guides := sdkGuides(dsnValue)
	if p.Platform == event.PlatformOther {
		guides = firstGuide(guides, event.PlatformOther)
	} else {
		// Java's Sentry SDK is set up as any other: with the DSN.
		guides = guidesFor(guides, map[string]string{event.PlatformJava: event.PlatformOther}[p.Platform], p.Platform)
	}
	writeJSON(w, http.StatusOK, guides)
	return nil
}

// guidesFor is the guide of a project's platform alone, the first of ids that names one, as the
// project was made for that language. Without one, all of them are offered.
func guidesFor(guides []setupGuideJSON, ids ...string) []setupGuideJSON {
	for _, id := range ids {
		if i := slices.IndexFunc(guides, func(g setupGuideJSON) bool { return g.ID == id }); i >= 0 {
			return guides[i : i+1]
		}
	}
	return guides
}

// firstGuide moves the guide with the given ID to the front, keeping the others in order.
func firstGuide(guides []setupGuideJSON, id string) []setupGuideJSON {
	if i := slices.IndexFunc(guides, func(g setupGuideJSON) bool { return g.ID == id }); i > 0 {
		g := guides[i]
		copy(guides[1:i+1], guides[:i])
		guides[0] = g
	}
	return guides
}

func sdkGuides(dsnValue string) []setupGuideJSON {
	testError := func(language, code string) setupStepJSON {
		return setupStepJSON{Title: "Send a test error", Language: language, Code: code}
	}
	return []setupGuideJSON{
		{
			ID:      event.PlatformJavaScript,
			Label:   "JavaScript",
			DocsURL: "https://docs.sentry.io/platforms/javascript/",
			Steps: []setupStepJSON{
				{Title: "Install the SDK", Language: "shell", Code: "npm install @sentry/browser"},
				{
					Title:       "Initialize it",
					Description: "Do this as early as possible when your app starts.",
					Language:    "javascript",
					Code: `import * as Sentry from "@sentry/browser";

Sentry.init({
  dsn: "` + dsnValue + `",
});`,
				},
				testError("javascript", `Sentry.captureException(new Error("Hello from Tracelet"));`),
			},
		},
		{
			ID:      event.PlatformNode,
			Label:   "Node.js",
			DocsURL: "https://docs.sentry.io/platforms/javascript/guides/node/",
			Steps: []setupStepJSON{
				{Title: "Install the SDK", Language: "shell", Code: "npm install @sentry/node"},
				{
					Title:    "Create instrument.js",
					Language: "javascript",
					Code: `const Sentry = require("@sentry/node");

Sentry.init({
  dsn: "` + dsnValue + `",
});`,
				},
				{
					Title:       "Load it first",
					Description: "Require it before any other module. With ES modules, start Node with --import ./instrument.mjs instead.",
					Language:    "javascript",
					Code:        `require("./instrument.js");`,
				},
				testError("javascript", `Sentry.captureException(new Error("Hello from Tracelet"));`),
			},
		},
		{
			ID:      event.PlatformPython,
			Label:   "Python",
			DocsURL: "https://docs.sentry.io/platforms/python/",
			Steps: []setupStepJSON{
				{Title: "Install the SDK", Language: "shell", Code: "pip install sentry-sdk"},
				{
					Title:       "Initialize it",
					Description: "Do this as early as possible when your app starts.",
					Language:    "python",
					Code: `import sentry_sdk

sentry_sdk.init(
    dsn="` + dsnValue + `",
)`,
				},
				testError("python", "division_by_zero = 1 / 0"),
			},
		},
		{
			ID:      event.PlatformGo,
			Label:   "Go",
			DocsURL: "https://docs.sentry.io/platforms/go/",
			Steps: []setupStepJSON{
				{Title: "Install the SDK", Language: "shell", Code: "go get github.com/getsentry/sentry-go"},
				{
					Title:       "Initialize it",
					Description: "Flush before the program exits so buffered events are sent.",
					Language:    "go",
					Code: `import (
	"errors"
	"log"
	"time"

	"github.com/getsentry/sentry-go"
)

func main() {
	err := sentry.Init(sentry.ClientOptions{
		Dsn: "` + dsnValue + `",
	})
	if err != nil {
		log.Fatalf("sentry.Init: %s", err)
	}
	defer sentry.Flush(2 * time.Second)
}`,
				},
				testError("go", `sentry.CaptureException(errors.New("hello from Tracelet"))`),
			},
		},
		{
			ID:      event.PlatformOther,
			Label:   "Other",
			DocsURL: "https://docs.sentry.io/platforms/",
			Steps: []setupStepJSON{{
				Title:       "Use any Sentry SDK",
				Description: "Install the SDK for your language and pass it this DSN, usually in its init call or the SENTRY_DSN environment variable.",
				Language:    "shell",
				Code:        "SENTRY_DSN=" + dsnValue,
			}},
		},
	}
}
