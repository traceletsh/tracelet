package api

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/store"
	"github.com/traceletsh/tracelet/internal/uptime"
)

const maxEnvironmentLength = 64

type uptimeInput struct {
	Project           string  `json:"project"`
	Name              *string `json:"name"`
	URL               *string `json:"url"`
	Method            *string `json:"method"`
	Interval          *int    `json:"interval"`
	Timeout           *int    `json:"timeout"`
	ExpectedStatus    *string `json:"expected_status"`
	BodyContains      *string `json:"body_contains"`
	Environment       *string `json:"environment"`
	TraceRequests     *bool   `json:"trace_requests"`
	FailureThreshold  *int    `json:"failure_threshold"`
	RecoveryThreshold *int    `json:"recovery_threshold"`
	Muted             *bool   `json:"muted"`
	Paused            *bool   `json:"paused"`
}

// settings reports whether the input changes more than muting and pausing, which any member
// may do.
func (in uptimeInput) settings() bool {
	return in.Name != nil || in.URL != nil || in.Method != nil || in.Interval != nil || in.Timeout != nil ||
		in.ExpectedStatus != nil || in.BodyContains != nil || in.Environment != nil || in.TraceRequests != nil ||
		in.FailureThreshold != nil || in.RecoveryThreshold != nil
}

// apply checks the input and sets it on c.
func (in uptimeInput) apply(c *uptime.Check, allowPrivate bool, f fieldErrors) {
	if in.URL != nil {
		u, err := uptime.ParseURL(*in.URL, allowPrivate)
		if err != nil {
			f["url"] = err.Error()
		}
		c.URL = u
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			name = defaultCheckName(c.URL)
		}
		if len([]rune(name)) > uptime.MaxNameLength {
			f["name"] = "Must be at most " + strconv.Itoa(uptime.MaxNameLength) + " characters."
		}
		c.Name = name
	}
	if in.Method != nil {
		switch m := strings.ToUpper(strings.TrimSpace(*in.Method)); m {
		case http.MethodGet, http.MethodHead:
			c.Method = m
		default:
			f["method"] = "Choose GET or HEAD."
		}
	}
	seconds := func(field string, v *int, dst *time.Duration, lo, hi time.Duration, message string) {
		if v == nil {
			return
		}
		d := time.Duration(*v) * time.Second
		if d < lo || d > hi {
			f[field] = message
			return
		}
		*dst = d
	}
	seconds("interval", in.Interval, &c.Interval, uptime.MinInterval, uptime.MaxInterval, "Must be from 30 seconds to 24 hours.")
	seconds("timeout", in.Timeout, &c.Timeout, time.Second, uptime.MaxTimeout, "Must be 1 to 60 seconds.")
	if c.Timeout > c.Interval && f["timeout"] == "" && f["interval"] == "" {
		f["timeout"] = "Must be no longer than the interval."
	}
	if in.ExpectedStatus != nil {
		s, err := uptime.ParseStatuses(*in.ExpectedStatus)
		if err != nil {
			f["expected_status"] = "Enter status codes or ranges, such as 200-299, 301."
		}
		c.Statuses = s
	}
	if in.BodyContains != nil {
		c.BodyContains = strings.TrimSpace(*in.BodyContains)
		if len([]rune(c.BodyContains)) > uptime.MaxBodyContains {
			f["body_contains"] = "Must be at most " + strconv.Itoa(uptime.MaxBodyContains) + " characters."
		}
	}
	if c.BodyContains != "" && c.Method == http.MethodHead && f["method"] == "" {
		f["body_contains"] = "HEAD responses have no body; use GET to look for text."
	}
	if in.Environment != nil {
		env := strings.TrimSpace(*in.Environment)
		switch n := len([]rune(env)); {
		case n == 0:
			f["environment"] = "Enter an environment."
		case n > maxEnvironmentLength:
			f["environment"] = "Must be at most " + strconv.Itoa(maxEnvironmentLength) + " characters."
		}
		c.Environment = env
	}
	if in.TraceRequests != nil {
		c.TraceRequests = *in.TraceRequests
	}
	threshold := func(field string, v *int, dst *int) {
		if v == nil {
			return
		}
		if *v < 1 || *v > uptime.MaxThreshold {
			f[field] = "Must be a number of checks from 1 to " + strconv.Itoa(uptime.MaxThreshold) + "."
			return
		}
		*dst = *v
	}
	threshold("failure_threshold", in.FailureThreshold, &c.FailureThreshold)
	threshold("recovery_threshold", in.RecoveryThreshold, &c.RecoveryThreshold)
	if in.Muted != nil {
		c.Muted = *in.Muted
	}
	if in.Paused != nil {
		c.Paused = *in.Paused
	}
}

// defaultCheckName names a check after its host and path.
func defaultCheckName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	name := u.Host + strings.TrimSuffix(u.Path, "/")
	if r := []rune(name); len(r) > uptime.MaxNameLength {
		name = string(r[:uptime.MaxNameLength])
	}
	return name
}

// newUptimeCheck reads a check from a create or test request.
func (a *API) newUptimeCheck(w http.ResponseWriter, r *http.Request, m store.Membership) (uptime.Check, []store.Project, error) {
	var in uptimeInput
	if err := decode(w, r, &in); err != nil {
		return uptime.Check{}, nil, err
	}
	f := fieldErrors{}
	projects, ids, err := a.projectsNamed(r, m, []string{in.Project}, f)
	if err != nil {
		return uptime.Check{}, nil, err
	}
	if in.URL == nil {
		empty := ""
		in.URL = &empty
	}
	if in.Name == nil {
		empty := ""
		in.Name = &empty
	}
	c := uptime.New(0, "", a.now())
	in.apply(&c, a.uptime.AllowPrivateNetworks, f)
	if err := f.err(); err != nil {
		return c, nil, err
	}
	c.ProjectID = ids[0]
	return c, projects, nil
}

func (a *API) createUptimeCheck(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	c, projects, err := a.newUptimeCheck(w, r, m)
	if err != nil {
		return err
	}
	err = a.store.CreateUptimeCheck(r.Context(), &c, a.uptime.MaxPerProject)
	if errors.Is(err, store.ErrUptimeLimit) {
		return invalid(fieldErrors{"project": "The project has " + strconv.Itoa(a.uptime.MaxPerProject) + " uptime checks, as many as this server allows."})
	}
	if err != nil {
		return err
	}
	row, err := a.store.GetUptimeCheck(r.Context(), []int64{c.ProjectID}, c.ID)
	if err != nil {
		return err
	}
	var project store.Project
	for _, p := range projects {
		if p.ID == c.ProjectID {
			project = p
		}
	}
	writeJSON(w, http.StatusCreated, uptimeCheckOut(row, project))
	return nil
}

// updateUptimeCheck edits a check. Members may mute and pause; settings are for owners and
// admins.
func (a *API) updateUptimeCheck(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	row, p, err := a.orgUptimeCheck(r, m)
	if err != nil {
		return err
	}
	var in uptimeInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if in.settings() && !canManage(m.Role) {
		return errForbidden
	}
	f := fieldErrors{}
	in.apply(&row.Check, a.uptime.AllowPrivateNetworks, f)
	if err := f.err(); err != nil {
		return err
	}
	if err := a.store.UpdateUptimeCheck(r.Context(), row.Check); errors.Is(err, store.ErrNotFound) {
		return errNotFound
	} else if err != nil {
		return err
	}
	if row, err = a.store.GetUptimeCheck(r.Context(), []int64{p.ID}, row.Check.ID); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, uptimeCheckOut(row, p))
	return nil
}

// testUptimeCheck requests a URL once with the settings given, without saving anything.
func (a *API) testUptimeCheck(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	c, _, err := a.newUptimeCheck(w, r, m)
	if err != nil {
		return err
	}
	res := a.uptimeChecker.Run(r.Context(), c)
	out := uptimeResultJSON{
		CheckedAt: res.At.UTC(), OK: res.OK, DurationMS: res.Duration.Milliseconds(),
		Reason: optional(string(res.Reason)), Detail: optional(res.Detail),
	}
	if res.StatusCode > 0 {
		code := int64(res.StatusCode)
		out.StatusCode = &code
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}
