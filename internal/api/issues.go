package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/store"
)

// Every member of an organization can see and triage its issues.

const (
	defaultIssuePageSize = 25
	maxIssuePageSize     = 100
	eventPageSize        = 50
	maxQueryLength       = 200
	maxReleaseLength     = 200
	maxBulkIssues        = 100
	releasesShown        = 50
	maxSnooze            = 365 * 24 * time.Hour
	maxSnoozeCount       = 1_000_000_000
)

type issueProjectJSON struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
}

type issueJSON struct {
	ID int64 `json:"id"`
	// ShortID names the issue in conversation, like SHOP-12: the project and its number there.
	ShortID           string           `json:"short_id"`
	Number            int64            `json:"number"`
	Project           issueProjectJSON `json:"project"`
	Type              string           `json:"type"`
	Title             string           `json:"title"`
	Culprit           string           `json:"culprit"`
	Level             string           `json:"level"`
	Priority          string           `json:"priority"`
	Platform          string           `json:"platform"`
	Metadata          json.RawMessage  `json:"metadata"`
	Status            string           `json:"status"`
	ResolvedAt        *time.Time       `json:"resolved_at"`
	ResolvedInRelease *string          `json:"resolved_in_release"`
	// ResolvedInNextRelease: events from releases first seen after resolving reopen it.
	ResolvedInNextRelease bool          `json:"resolved_in_next_release"`
	RegressedAt           *time.Time    `json:"regressed_at"`
	Assignee              *assigneeJSON `json:"assignee"`
	// Snooze is set on an ignored issue that comes back on its own.
	Snooze       *snoozeJSON `json:"snooze"`
	FirstSeenAt  time.Time   `json:"first_seen_at"`
	LastSeenAt   time.Time   `json:"last_seen_at"`
	Events       int64       `json:"events"`
	Users        int64       `json:"users"`
	FirstRelease *string     `json:"first_release"`
	LastRelease  *string     `json:"last_release"`
	// Stats24h counts events per hour over the last day, oldest first; the last entry is the
	// current hour.
	Stats24h []int64 `json:"stats_24h"`
	// Hourly30d counts events per hour over the last 30 days, oldest first, only on a single
	// issue. Hours rather than days let the browser draw days in the viewer's time zone.
	Hourly30d []int64 `json:"hourly_30d,omitempty"`
	// With a list's period: events and users within it, and events per hour over it, oldest
	// first, ending with the current hour.
	PeriodEvents *int64  `json:"period_events,omitempty"`
	PeriodUsers  *int64  `json:"period_users,omitempty"`
	PeriodHourly []int64 `json:"period_hourly,omitempty"`
}

type assigneeJSON struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// snoozeJSON says when an ignored issue comes back: at a time, or once it has this many
// events or users in all, whichever comes first.
type snoozeJSON struct {
	Until  *time.Time `json:"until"`
	Events *int64     `json:"events"`
	Users  *int64     `json:"users"`
}

func optionalCount(n int64) *int64 {
	if n == 0 {
		return nil
	}
	return &n
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toIssue(i store.Issue, p store.Project) issueJSON {
	metadata := json.RawMessage(i.Metadata)
	if !json.Valid(metadata) {
		metadata = json.RawMessage("{}")
	}
	var snooze *snoozeJSON
	if i.Status == store.IssueIgnored && (i.SnoozeUntil != nil || i.SnoozeUntilEvents > 0 || i.SnoozeUntilUsers > 0) {
		snooze = &snoozeJSON{Until: i.SnoozeUntil, Events: optionalCount(i.SnoozeUntilEvents), Users: optionalCount(i.SnoozeUntilUsers)}
	}
	return issueJSON{
		ID:                    i.ID,
		ShortID:               strings.ToUpper(p.Slug) + "-" + strconv.FormatInt(i.Number, 10),
		Number:                i.Number,
		Project:               issueProjectJSON{ID: p.ID, Slug: p.Slug, Name: p.Name, Platform: p.Platform},
		Type:                  i.Type,
		Title:                 i.Title,
		Culprit:               i.Culprit,
		Level:                 i.Level,
		Priority:              string(i.Priority),
		Platform:              i.Platform,
		Metadata:              metadata,
		Status:                string(i.Status),
		ResolvedAt:            i.ResolvedAt,
		ResolvedInRelease:     optional(i.ResolvedInRelease),
		ResolvedInNextRelease: i.ResolvedInNextRelease,
		RegressedAt:           i.RegressedAt,
		Snooze:                snooze,
		FirstSeenAt:           i.FirstSeenAt,
		LastSeenAt:            i.LastSeenAt,
		Events:                i.TimesSeen,
		Users:                 i.UsersSeen,
		FirstRelease:          optional(i.FirstRelease),
		LastRelease:           optional(i.LastRelease),
		Stats24h:              make([]int64, 24),
	}
}

const (
	hoursIn30Days = 30 * 24
	hoursIn14Days = 14 * 24
	newIssueDays  = 7
)

// addAssignees names the issues' assignees; ids are the issues' assignee IDs, in order.
func (a *API) addAssignees(r *http.Request, orgID int64, issues []issueJSON, ids []int64) error {
	if !slices.ContainsFunc(ids, func(id int64) bool { return id != 0 }) {
		return nil
	}
	members, err := a.store.Members(r.Context(), orgID)
	if err != nil {
		return err
	}
	byID := map[int64]store.Member{}
	for _, m := range members {
		byID[m.UserID] = m
	}
	for n, id := range ids {
		if m, ok := byID[id]; ok {
			issues[n].Assignee = &assigneeJSON{ID: m.UserID, Name: m.Name, Email: m.Email}
		}
	}
	return nil
}

// addStats fills the issues' charts from their hourly counts.
func (a *API) addStats(r *http.Request, issues []issueJSON, month bool) error {
	hour := a.now().UTC().Truncate(time.Hour)
	since := hour.Add(-23 * time.Hour)
	if month {
		since = hour.Add(-(hoursIn30Days - 1) * time.Hour)
	}
	ids := make([]int64, 0, len(issues))
	for _, i := range issues {
		ids = append(ids, i.ID)
	}
	hourly, err := a.store.IssuesHourly(r.Context(), ids, since)
	if err != nil {
		return err
	}
	for n := range issues {
		i := &issues[n]
		if month {
			i.Hourly30d = make([]int64, hoursIn30Days)
		}
		for _, h := range hourly[i.ID] {
			back := int(hour.Sub(h.Hour) / time.Hour)
			if back >= 0 && back < 24 {
				i.Stats24h[23-back] += h.Count
			}
			if month && back >= 0 && back < hoursIn30Days {
				i.Hourly30d[hoursIn30Days-1-back] += h.Count
			}
		}
	}
	return nil
}

type issuePageJSON struct {
	Issues []issueJSON `json:"issues"`
	Page   int         `json:"page"`
	Pages  int         `json:"pages"`
	Total  int64       `json:"total"`
	// Counts are how many issues match the other filters in each status.
	Counts map[store.IssueStatus]int64 `json:"counts"`
}

// issuePeriods are the time ranges a list can cover, in hours.
var issuePeriods = map[string]int{"24h": 24, "7d": 7 * 24, "14d": 14 * 24, "30d": 30 * 24, "90d": 90 * 24}

const (
	maxScopeValues = 50
	maxValueLength = 200
	releasesListed = 100
)

var issueLevels = []string{"fatal", "error", "warning", "info", "debug"}

var issuePriorities = []store.IssuePriority{store.PriorityHigh, store.PriorityMedium, store.PriorityLow}

func validPriority(p string) bool { return slices.Contains(issuePriorities, store.IssuePriority(p)) }

var issueStatuses = []store.IssueStatus{store.IssueUnresolved, store.IssueResolved, store.IssueIgnored}

func validStatus(s string) bool { return slices.Contains(issueStatuses, store.IssueStatus(s)) }

// listIssues serves a page of the organization's issues. Query parameters: project (a slug,
// repeatable), environment and release (repeatable; issues seen in any), period (24h, 7d,
// 14d, 30d or 90d: issues seen within it, with their events and users counted within it),
// status (unresolved by default, or resolved, ignored or all), priority (high,
// medium or low, repeatable; any by default), level (fatal, error, warning, info or debug,
// repeatable; any by default), assignee (me, none or a member's user ID), query (text in the
// title or culprit), sort (last_seen, first_seen, events or users), page and limit.
func (a *API) listIssues(w http.ResponseWriter, r *http.Request, u store.User, m store.Membership) error {
	params := r.URL.Query()
	f := fieldErrors{}
	filter := store.IssueFilter{
		OrganizationID: m.ID,
		Status:         store.IssueUnresolved,
		Query:          params.Get("query"),
		Sort:           store.IssueSort(params.Get("sort")),
		Limit:          defaultIssuePageSize,
	}
	switch status := params.Get("status"); {
	case status == "all":
		filter.Status = ""
	case validStatus(status):
		filter.Status = store.IssueStatus(status)
	case status != "":
		f["status"] = "Must be unresolved, resolved, ignored or all."
	}
	if filter.Sort == "" {
		filter.Sort = store.SortLastSeen
	} else if !filter.Sort.Valid() {
		f["sort"] = "Must be last_seen, first_seen, events or users."
	}
	for _, p := range params["priority"] {
		if !validPriority(p) {
			f["priority"] = "Must be high, medium or low."
			continue
		}
		filter.Priorities = append(filter.Priorities, store.IssuePriority(p))
	}
	for _, level := range params["level"] {
		if !slices.Contains(issueLevels, level) {
			f["level"] = "Must be fatal, error, warning, info or debug."
			continue
		}
		filter.Levels = append(filter.Levels, level)
	}
	switch assignee := params.Get("assignee"); assignee {
	case "":
	case "me":
		filter.AssigneeID = u.ID
	case "none":
		filter.Unassigned = true
	default:
		id, err := strconv.ParseInt(assignee, 10, 64)
		if err != nil || id < 1 {
			f["assignee"] = "Must be me, none or a member's user ID."
		}
		filter.AssigneeID = id
	}
	filter.Environments = scopeValues(params["environment"], "environment", f)
	filter.Releases = scopeValues(params["release"], "release", f)
	if v := scopeValues(params["first_release"], "first_release", f); len(v) > 0 {
		filter.FirstRelease = v[0]
	}
	hours := 0
	if p := params.Get("period"); p != "" {
		var ok bool
		if hours, ok = issuePeriods[p]; !ok {
			f["period"] = "Must be 24h, 7d, 14d, 30d or 90d."
		}
	}
	if hours > 0 {
		filter.Since = a.now().UTC().Truncate(time.Hour).Add(-time.Duration(hours-1) * time.Hour)
	}
	if len([]rune(filter.Query)) > maxQueryLength {
		f["query"] = "Must be at most " + strconv.Itoa(maxQueryLength) + " characters."
	}
	if v := params.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxIssuePageSize {
			f["limit"] = "Must be between 1 and " + strconv.Itoa(maxIssuePageSize) + "."
		}
		filter.Limit = n
	}
	number, err := pageParam(r)
	if err != nil {
		return err
	}
	projects, ids, err := a.projectsNamed(r, m, params["project"], f)
	if err != nil {
		return err
	}
	filter.ProjectIDs = ids
	if err := f.err(); err != nil {
		return err
	}
	byID := map[int64]store.Project{}
	for _, p := range projects {
		byID[p.ID] = p
	}

	counts, err := a.store.CountIssues(r.Context(), filter)
	if err != nil {
		return err
	}
	out := issuePageJSON{Counts: map[store.IssueStatus]int64{}}
	for _, s := range issueStatuses {
		out.Counts[s] = counts[s]
		if filter.Status == "" || filter.Status == s {
			out.Total += counts[s]
		}
	}
	out.Page, out.Pages = pageOf(number, out.Total, filter.Limit)
	filter.Offset = (out.Page - 1) * filter.Limit
	page, err := a.store.ListIssues(r.Context(), filter)
	if err != nil {
		return err
	}
	out.Issues = make([]issueJSON, 0, len(page.Issues))
	assignees := make([]int64, 0, len(page.Issues))
	for _, i := range page.Issues {
		issue := toIssue(i, byID[i.ProjectID])
		if hours > 0 {
			issue.PeriodEvents, issue.PeriodUsers = &i.PeriodEvents, &i.PeriodUsers
		}
		out.Issues = append(out.Issues, issue)
		assignees = append(assignees, i.AssigneeID)
	}
	if err := a.addAssignees(r, m.ID, out.Issues, assignees); err != nil {
		return err
	}
	if err := a.addStats(r, out.Issues, false); err != nil {
		return err
	}
	if err := a.addPeriodStats(r, out.Issues, hours); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// scopeValues checks a repeatable filter such as environment or release.
func scopeValues(values []string, name string, f fieldErrors) []string {
	if len(values) > maxScopeValues {
		f[name] = "Choose at most " + strconv.Itoa(maxScopeValues) + "."
	}
	for _, v := range values {
		if v == "" || len([]rune(v)) > maxValueLength {
			f[name] = "Each must be 1 to " + strconv.Itoa(maxValueLength) + " characters."
		}
	}
	return values
}

// projectsNamed returns the organization's projects and the ids of those the slugs name; an
// unknown slug is a field error.
func (a *API) projectsNamed(r *http.Request, m store.Membership, slugs []string, f fieldErrors) ([]store.Project, []int64, error) {
	projects, err := a.store.Projects(r.Context(), m.ID)
	if err != nil {
		return nil, nil, err
	}
	var ids []int64
	for _, slug := range slugs {
		i := slices.IndexFunc(projects, func(p store.Project) bool { return p.Slug == slug })
		if i < 0 {
			f["project"] = "No project with this URL in the organization."
			continue
		}
		ids = append(ids, projects[i].ID)
	}
	return projects, ids, nil
}

// addPeriodStats fills the issues' hourly counts over the last hours, if any.
func (a *API) addPeriodStats(r *http.Request, issues []issueJSON, hours int) error {
	if hours == 0 || len(issues) == 0 {
		return nil
	}
	hour := a.now().UTC().Truncate(time.Hour)
	ids := make([]int64, 0, len(issues))
	for _, i := range issues {
		ids = append(ids, i.ID)
	}
	hourly, err := a.store.IssuesHourly(r.Context(), ids, hour.Add(-time.Duration(hours-1)*time.Hour))
	if err != nil {
		return err
	}
	for n := range issues {
		i := &issues[n]
		i.PeriodHourly = make([]int64, hours)
		for _, h := range hourly[i.ID] {
			if back := int(hour.Sub(h.Hour) / time.Hour); back >= 0 && back < hours {
				i.PeriodHourly[hours-1-back] += h.Count
			}
		}
	}
	return nil
}

// listEnvironments names the environments of the organization's projects, or of the projects
// named by the repeatable project parameter, most recently seen first.
func (a *API) listEnvironments(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	f := fieldErrors{}
	_, ids, err := a.projectsNamed(r, m, r.URL.Query()["project"], f)
	if err != nil {
		return err
	}
	if err := f.err(); err != nil {
		return err
	}
	names, err := a.store.Environments(r.Context(), m.ID, ids)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, append([]string{}, names...))
	return nil
}

// listOrganizationReleases lists the releases of the organization's projects, or of those the
// repeatable project parameter names, newest first; query narrows them to versions containing
// it.
func (a *API) listOrganizationReleases(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	params := r.URL.Query()
	f := fieldErrors{}
	_, ids, err := a.projectsNamed(r, m, params["project"], f)
	if err != nil {
		return err
	}
	if len([]rune(params.Get("query"))) > maxValueLength {
		f["query"] = "Must be at most " + strconv.Itoa(maxValueLength) + " characters."
	}
	if err := f.err(); err != nil {
		return err
	}
	releases, err := a.store.OrganizationReleases(r.Context(), m.ID, ids, params.Get("query"), releasesListed)
	if err != nil {
		return err
	}
	out := make([]releaseJSON, 0, len(releases))
	for _, rel := range releases {
		out = append(out, releaseJSON{Version: rel.Version, FirstSeenAt: rel.FirstSeenAt, LastSeenAt: rel.LastSeenAt})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// requireIssue loads the {issue} path value from the member's organization.
func (a *API) requireIssue(h func(w http.ResponseWriter, r *http.Request, m store.Membership, i store.Issue) error) handlerFunc {
	return a.requireMember(func(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
		id, err := strconv.ParseInt(r.PathValue("issue"), 10, 64)
		if err != nil {
			return errNotFound
		}
		i, err := a.store.IssueInOrganization(r.Context(), m.ID, id)
		if err != nil {
			return err
		}
		return h(w, r, m, i)
	})
}

func (a *API) writeIssue(w http.ResponseWriter, r *http.Request, orgID int64, i store.Issue) error {
	p, err := a.store.ProjectByID(r.Context(), i.ProjectID)
	if err != nil {
		return err
	}
	out := []issueJSON{toIssue(i, p)}
	if err := a.addAssignees(r, orgID, out, []int64{i.AssigneeID}); err != nil {
		return err
	}
	if err := a.addStats(r, out, true); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out[0])
	return nil
}

func (a *API) getIssue(w http.ResponseWriter, r *http.Request, m store.Membership, i store.Issue) error {
	return a.writeIssue(w, r, m.ID, i)
}

// updateIssueRequest changes the status, priority or assignee; a field left out stays as it is.
type updateIssueRequest struct {
	Status string `json:"status"`
	// ResolvedInRelease, with status resolved, keeps events from older releases from
	// reopening the issue.
	ResolvedInRelease string `json:"resolved_in_release"`
	// ResolvedInNextRelease, with status resolved, keeps events from releases already seen
	// from reopening the issue.
	ResolvedInNextRelease bool `json:"resolved_in_next_release"`
	// Snooze, with status ignored, brings the issue back on its own.
	Snooze   *snoozeRequest `json:"snooze"`
	Priority string         `json:"priority"`
	// Assignee is a member's user ID, or null to unassign.
	Assignee json.RawMessage `json:"assignee"`
}

// snoozeRequest ends an ignore at a time, or after this many more events or users, whichever
// comes first.
type snoozeRequest struct {
	Until  *time.Time `json:"until"`
	Events int64      `json:"events"`
	Users  int64      `json:"users"`
}

// assign reports whether the request changes the assignee, and to whom; 0 is nobody.
func (req updateIssueRequest) assign() (bool, int64, error) {
	if len(req.Assignee) == 0 {
		return false, 0, nil
	}
	var id *int64
	if err := json.Unmarshal(req.Assignee, &id); err != nil || (id != nil && *id < 1) {
		return true, 0, errors.New("must be a member's user ID or null")
	}
	if id == nil {
		return true, 0, nil
	}
	return true, *id, nil
}

func (a *API) checkUpdate(r *http.Request, orgID int64, req updateIssueRequest, f fieldErrors) error {
	req.check(a.now(), f)
	assign, id, invalidAssignee := req.assign()
	if invalidAssignee != nil {
		f["assignee"] = "Must be a member's user ID or null."
	}
	if req.Status == "" && req.Priority == "" && !assign {
		f["status"] = "Give a status, a priority or an assignee."
	}
	if assign && id != 0 {
		_, err := a.store.Member(r.Context(), orgID, id)
		if errors.Is(err, store.ErrNotFound) {
			f["assignee"] = "Must be a member of the organization."
			return nil
		}
		return err
	}
	return nil
}

func (req updateIssueRequest) check(now time.Time, f fieldErrors) {
	if req.Status != "" && !validStatus(req.Status) {
		f["status"] = "Must be unresolved, resolved or ignored."
	}
	if req.Priority != "" && !validPriority(req.Priority) {
		f["priority"] = "Must be high, medium or low."
	}
	switch {
	case req.ResolvedInRelease != "" && req.Status != string(store.IssueResolved):
		f["resolved_in_release"] = "Only resolving takes a release."
	case len([]rune(req.ResolvedInRelease)) > maxReleaseLength:
		f["resolved_in_release"] = "Must be at most " + strconv.Itoa(maxReleaseLength) + " characters."
	}
	switch {
	case req.ResolvedInNextRelease && req.Status != string(store.IssueResolved):
		f["resolved_in_next_release"] = "Only resolving takes the next release."
	case req.ResolvedInNextRelease && req.ResolvedInRelease != "":
		f["resolved_in_next_release"] = "Give a release or the next release, not both."
	}
	if s := req.Snooze; s != nil {
		switch {
		case req.Status != string(store.IssueIgnored):
			f["snooze"] = "Only ignoring takes a snooze."
		case s.Until == nil && s.Events == 0 && s.Users == 0:
			f["snooze"] = "Give a time, a number of events or a number of users."
		case s.Until != nil && (!s.Until.After(now) || s.Until.After(now.Add(maxSnooze))):
			f["snooze"] = "The time must be in the next year."
		case s.Events < 0 || s.Users < 0 || s.Events > maxSnoozeCount || s.Users > maxSnoozeCount:
			f["snooze"] = "Counts must be between 1 and " + strconv.Itoa(maxSnoozeCount) + "."
		}
	}
}

func (req updateIssueRequest) change() store.IssueChange {
	c := store.IssueChange{
		Status:                store.IssueStatus(req.Status),
		ResolvedInRelease:     strings.TrimSpace(req.ResolvedInRelease),
		ResolvedInNextRelease: req.ResolvedInNextRelease,
		Priority:              store.IssuePriority(req.Priority),
	}
	c.Assign, c.AssigneeID, _ = req.assign()
	if s := req.Snooze; s != nil {
		c.Snooze = store.Snooze{Events: s.Events, Users: s.Users}
		if s.Until != nil {
			c.Snooze.Until = *s.Until
		}
	}
	return c
}

func (a *API) updateIssue(w http.ResponseWriter, r *http.Request, m store.Membership, i store.Issue) error {
	var req updateIssueRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	if err := a.checkUpdate(r, m.ID, req, f); err != nil {
		return err
	}
	if err := f.err(); err != nil {
		return err
	}
	_, err := a.store.UpdateIssues(r.Context(), m.ID, []int64{i.ID}, req.change())
	if err != nil {
		return err
	}
	i, err = a.store.IssueInOrganization(r.Context(), m.ID, i.ID)
	if err != nil {
		return err
	}
	return a.writeIssue(w, r, m.ID, i)
}

type updateIssuesRequest struct {
	IDs []int64 `json:"ids"`
	updateIssueRequest
}

func (a *API) updateIssues(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	var req updateIssuesRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	if err := a.checkUpdate(r, m.ID, req.updateIssueRequest, f); err != nil {
		return err
	}
	if len(req.IDs) == 0 || len(req.IDs) > maxBulkIssues {
		f["ids"] = "Choose between 1 and " + strconv.Itoa(maxBulkIssues) + " issues."
	}
	if err := f.err(); err != nil {
		return err
	}
	n, err := a.store.UpdateIssues(r.Context(), m.ID, req.IDs, req.change())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]int64{"updated": n})
	return nil
}

type eventSummaryJSON struct {
	ID          string    `json:"id"`
	Timestamp   time.Time `json:"timestamp"`
	ReceivedAt  time.Time `json:"received_at"`
	Level       string    `json:"level"`
	Title       string    `json:"title"`
	Release     *string   `json:"release"`
	Environment *string   `json:"environment"`
}

type eventPageJSON struct {
	Events     []eventSummaryJSON `json:"events"`
	NextCursor *string            `json:"next_cursor"`
}

// listIssueEvents serves the issue's events newest first, a page at a time.
func (a *API) listIssueEvents(w http.ResponseWriter, r *http.Request, _ store.Membership, i store.Issue) error {
	var before int64
	if c := r.URL.Query().Get("cursor"); c != "" {
		n, err := strconv.ParseInt(c, 10, 64)
		if err != nil || n < 1 {
			return invalid(fieldErrors{"cursor": "This page no longer exists; start from the first page."})
		}
		before = n
	}
	events, err := a.store.IssueEventsPage(r.Context(), i.ID, before, eventPageSize+1)
	if err != nil {
		return err
	}
	out := eventPageJSON{Events: make([]eventSummaryJSON, 0, len(events))}
	if len(events) > eventPageSize {
		events = events[:eventPageSize]
		out.NextCursor = optional(strconv.FormatInt(events[len(events)-1].ID, 10))
	}
	for _, e := range events {
		out.Events = append(out.Events, eventSummaryJSON{
			ID: e.EventID, Timestamp: e.Timestamp, ReceivedAt: e.ReceivedAt, Level: e.Level, Title: e.Title,
			Release: optional(e.Release), Environment: optional(e.Environment),
		})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type issueEventJSON struct {
	ID         string    `json:"id"`
	IssueID    int64     `json:"issue_id"`
	ReceivedAt time.Time `json:"received_at"`
	// OlderID and NewerID are the issue's events before and after this one, if any.
	OlderID *string `json:"older_id"`
	NewerID *string `json:"newer_id"`
	// Position counts this event among the issue's stored events, oldest first, out of Total.
	// Total can be below the issue's event count once retention has deleted old events.
	Position int64     `json:"position"`
	Total    int64     `json:"total"`
	Event    eventJSON `json:"event"`
}

// getIssueEvent serves one of the issue's events in full: {event} is an event ID, latest or
// oldest.
func (a *API) getIssueEvent(w http.ResponseWriter, r *http.Request, _ store.Membership, i store.Issue) error {
	e, err := a.store.EventOfIssue(r.Context(), i.ID, r.PathValue("event"))
	if err != nil {
		return err
	}
	decoded, err := event.Decode(e.Payload)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, issueEventJSON{
		ID: e.EventID, IssueID: i.ID, ReceivedAt: e.ReceivedAt,
		OlderID: optional(e.Older), NewerID: optional(e.Newer), Position: e.Position, Total: e.Total, Event: toEvent(decoded),
	})
	return nil
}

type releaseJSON struct {
	Version     string    `json:"version"`
	FirstSeenAt time.Time `json:"first_seen_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

func (a *API) listReleases(w http.ResponseWriter, r *http.Request, _ store.Membership, p store.Project) error {
	releases, err := a.store.Releases(r.Context(), p.ID, releasesShown)
	if err != nil {
		return err
	}
	out := make([]releaseJSON, 0, len(releases))
	for _, rel := range releases {
		out = append(out, releaseJSON{Version: rel.Version, FirstSeenAt: rel.FirstSeenAt, LastSeenAt: rel.LastSeenAt})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type projectOverviewJSON struct {
	Unresolved   int64 `json:"unresolved"`
	HighPriority int64 `json:"high_priority"`
	Regressed    int64 `json:"regressed"`
	// New7d counts issues first seen in the last 7 days, whatever their status.
	New7d int64 `json:"new_7d"`
	// Hourly14d counts events per hour over the last 14 days, oldest first, ending with the
	// current hour, so the browser can draw days in the viewer's time zone.
	Hourly14d []int64 `json:"hourly_14d"`
}

func (a *API) projectOverview(w http.ResponseWriter, r *http.Request, _ store.Membership, p store.Project) error {
	now := a.now().UTC()
	counts, err := a.store.ProjectIssueCounts(r.Context(), p.ID, now.Add(-newIssueDays*24*time.Hour))
	if err != nil {
		return err
	}
	hour := now.Truncate(time.Hour)
	hourly, err := a.store.ProjectHourly(r.Context(), p.ID, hour.Add(-(hoursIn14Days-1)*time.Hour))
	if err != nil {
		return err
	}
	out := projectOverviewJSON{
		Unresolved: counts.Unresolved, HighPriority: counts.HighPriority, Regressed: counts.Regressed,
		New7d: counts.New, Hourly14d: make([]int64, hoursIn14Days),
	}
	for _, h := range hourly {
		if back := int(hour.Sub(h.Hour) / time.Hour); back >= 0 && back < hoursIn14Days {
			out.Hourly14d[hoursIn14Days-1-back] += h.Count
		}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

const (
	// facetValues is how many values of each tag the issue page shows at first.
	facetValues = 5
	// tagValuesListed is how many values one tag lists in full.
	tagValuesListed = 1000
)

type tagFacetJSON struct {
	Key string `json:"key"`
	// Total is how many events carried the tag, Distinct how many values it has.
	Total    int64 `json:"total"`
	Distinct int64 `json:"distinct"`
	// Capped: the tag reached the values an issue keeps, so newer values went uncounted.
	Capped bool           `json:"capped"`
	Values []tagValueJSON `json:"values"`
}

type tagValueJSON struct {
	Value       string    `json:"value"`
	Count       int64     `json:"count"`
	FirstSeenAt time.Time `json:"first_seen_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

func toTagFacet(f store.TagFacet) tagFacetJSON {
	out := tagFacetJSON{Key: f.Key, Total: f.Total, Distinct: f.Distinct, Capped: f.Capped, Values: []tagValueJSON{}}
	for _, v := range f.Values {
		out.Values = append(out.Values, tagValueJSON{Value: v.Value, Count: v.Count, FirstSeenAt: v.FirstSeenAt, LastSeenAt: v.LastSeenAt})
	}
	return out
}

// listIssueTags shows how the issue's events split over each tag, environment and release
// included: each key with its most common values, keys in alphabetical order.
func (a *API) listIssueTags(w http.ResponseWriter, r *http.Request, _ store.Membership, i store.Issue) error {
	facets, err := a.store.IssueTagFacets(r.Context(), i.ID, facetValues)
	if err != nil {
		return err
	}
	out := make([]tagFacetJSON, 0, len(facets))
	for _, f := range facets {
		out = append(out, toTagFacet(f))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// getIssueTag lists the values of one of the issue's tags, most common first.
func (a *API) getIssueTag(w http.ResponseWriter, r *http.Request, _ store.Membership, i store.Issue) error {
	f, err := a.store.IssueTagValues(r.Context(), i.ID, r.PathValue("key"), tagValuesListed)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toTagFacet(f))
	return nil
}
