package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/traceletsh/tracelet/internal/dsn"
	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
)

// monitorSetup returns how to report a monitor's runs, with a client key of its project and
// its slug and settings filled in, the guide for the project's platform first.
func (a *API) monitorSetup(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	mon, p, _, err := a.orgMonitor(r, m)
	if err != nil {
		return err
	}
	keys, err := a.store.ProjectKeys(r.Context(), p.ID)
	if err != nil {
		return err
	}
	dsnValue, key := "<your DSN>", "<your client key>"
	for _, k := range keys {
		if k.Active {
			dsnValue, key = dsn.Build(a.ingestURL, k.PublicKey, k.ProjectID), k.PublicKey
			break
		}
	}
	base := strings.TrimRight(a.ingestURL.Scheme+"://"+a.ingestURL.Host+a.ingestURL.Path, "/")
	endpoint := base + "/api/" + strconv.FormatInt(p.ID, 10) + "/cron/" + mon.Slug + "/" + key + "/"
	guides := monitorGuides(mon, dsnValue, endpoint)
	first := map[string]string{"python": "python", "node": "node", "javascript": "node", "go": "go"}[p.Platform]
	slices.SortStableFunc(guides, func(x, y setupGuideJSON) int {
		switch {
		case x.ID == first && y.ID != first:
			return -1
		case y.ID == first && x.ID != first:
			return 1
		}
		return 0
	})
	writeJSON(w, http.StatusOK, guides)
	return nil
}

func monitorGuides(m monitor.Monitor, dsnValue, endpoint string) []setupGuideJSON {
	slug := strconv.Quote(m.Slug)
	return []setupGuideJSON{
		{
			ID:    "python",
			Label: "Python",
			Steps: []setupStepJSON{
				{Title: "Install the Sentry SDK", Language: "shell", Code: "pip install sentry-sdk"},
				{
					Title:       "Wrap the job",
					Description: "Each call reports a run: when it starts, and whether it finished or raised.",
					Language:    "python",
					Code: `import sentry_sdk
from sentry_sdk.crons import monitor

sentry_sdk.init(dsn="` + dsnValue + `")

` + pythonMonitor(m, slug) + `
def job():
    ...
`,
				},
			},
		},
		{
			ID:    "node",
			Label: "Node.js",
			Steps: []setupStepJSON{
				{Title: "Install the Sentry SDK", Language: "shell", Code: "npm install @sentry/node"},
				{
					Title:       "Wrap the job",
					Description: "Each call reports a run: when it starts, and whether it finished or threw.",
					Language:    "javascript",
					Code: `import * as Sentry from '@sentry/node'

Sentry.init({ dsn: '` + dsnValue + `' })

await Sentry.withMonitor(` + slug + `, async () => {
  // run the job
}` + nodeConfig(m) + `)
`,
				},
			},
		},
		{
			ID:    "go",
			Label: "Go",
			Steps: []setupStepJSON{
				{Title: "Install the Sentry SDK", Language: "shell", Code: "go get github.com/getsentry/sentry-go"},
				{
					Title:       "Report the start and the end of each run",
					Description: "Report CheckInStatusError instead when the job fails.",
					Language:    "go",
					Code: `sentry.Init(sentry.ClientOptions{Dsn: "` + dsnValue + `"})

id := sentry.CaptureCheckIn(&sentry.CheckIn{
	MonitorSlug: ` + slug + `,
	Status:      sentry.CheckInStatusInProgress,
}, ` + goConfig(m) + `)

// run the job

sentry.CaptureCheckIn(&sentry.CheckIn{
	ID:          *id,
	MonitorSlug: ` + slug + `,
	Status:      sentry.CheckInStatusOK,
}, nil)
sentry.Flush(2 * time.Second)
`,
				},
			},
		},
		{
			ID:    "http",
			Label: "HTTP",
			Steps: []setupStepJSON{
				{
					Title:       "Report the start of a run",
					Description: "Optional: without it, Tracelet can't tell how long a run took or when it hangs.",
					Language:    "shell",
					Code:        `curl -fsS "` + endpoint + `?status=in_progress"`,
				},
				{
					Title:       "Report how it ended",
					Description: "Send status=error when the job fails.",
					Language:    "shell",
					Code:        `curl -fsS "` + endpoint + `?check_in_id=latest&status=ok"`,
				},
			},
		},
	}
}

func pythonMonitor(m monitor.Monitor, slug string) string {
	if m.Schedule == nil {
		return "@monitor(monitor_slug=" + slug + ")"
	}
	schedule := `{"type": "crontab", "value": ` + strconv.Quote(m.Schedule.Value) + `}`
	if every, unit, ok := interval(m.Schedule); ok {
		schedule = `{"type": "interval", "value": ` + every + `, "unit": "` + unit + `"}`
	}
	return `@monitor(
    monitor_slug=` + slug + `,
    monitor_config={
        "schedule": ` + schedule + `,
        "timezone": ` + strconv.Quote(m.Schedule.Timezone) + `,
        "checkin_margin": ` + strconv.Itoa(m.Margin) + `,
        "max_runtime": ` + strconv.Itoa(m.MaxRuntime) + `,
    },
)`
}

func nodeConfig(m monitor.Monitor) string {
	if m.Schedule == nil {
		return ""
	}
	schedule := `{ type: 'crontab', value: '` + m.Schedule.Value + `' }`
	if every, unit, ok := interval(m.Schedule); ok {
		schedule = `{ type: 'interval', value: ` + every + `, unit: '` + unit + `' }`
	}
	return `, {
  schedule: ` + schedule + `,
  timezone: '` + m.Schedule.Timezone + `',
  checkinMargin: ` + strconv.Itoa(m.Margin) + `,
  maxRuntime: ` + strconv.Itoa(m.MaxRuntime) + `,
}`
}

func goConfig(m monitor.Monitor) string {
	if m.Schedule == nil {
		return "nil"
	}
	schedule := "sentry.CrontabSchedule(" + strconv.Quote(m.Schedule.Value) + ")"
	if every, unit, ok := interval(m.Schedule); ok {
		schedule = "sentry.IntervalSchedule(" + every + ", sentry.MonitorScheduleUnit" + strings.ToUpper(unit[:1]) + unit[1:] + ")"
	}
	return `&sentry.MonitorConfig{
	Schedule:      ` + schedule + `,
	Timezone:      ` + strconv.Quote(m.Schedule.Timezone) + `,
	CheckInMargin: ` + strconv.Itoa(m.Margin) + `,
	MaxRuntime:    ` + strconv.Itoa(m.MaxRuntime) + `,
}`
}

func interval(s *monitor.Schedule) (every, unit string, ok bool) {
	if s.Type != monitor.Interval {
		return "", "", false
	}
	every, unit, _ = strings.Cut(s.Value, " ")
	return every, unit, true
}
