package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/event"
	"github.com/tracelet-sh/tracelet/internal/store"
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
	RegressedAt       *time.Time       `json:"regressed_at"`
	FirstSeenAt       time.Time        `json:"first_seen_at"`
	LastSeenAt        time.Time        `json:"last_seen_at"`
	Events            int64            `json:"events"`
	Users             int64            `json:"users"`
	FirstRelease      *string          `json:"first_release"`
	LastRelease       *string          `json:"last_release"`
	// Stats24h counts events per hour over the last day, oldest first; the last entry is the
	// current hour.
	Stats24h []int64 `json:"stats_24h"`
	// Hourly30d counts events per hour over the last 30 days, oldest first, only on a single
	// issue. Hours rather than days let the browser draw days in the viewer's time zone.
	Hourly30d []int64 `json:"hourly_30d,omitempty"`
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
	return issueJSON{
		ID:                i.ID,
		ShortID:           strings.ToUpper(p.Slug) + "-" + strconv.FormatInt(i.Number, 10),
		Number:            i.Number,
		Project:           issueProjectJSON{ID: p.ID, Slug: p.Slug, Name: p.Name, Platform: p.Platform},
		Type:              i.Type,
		Title:             i.Title,
		Culprit:           i.Culprit,
		Level:             i.Level,
		Priority:          string(i.Priority),
		Platform:          i.Platform,
		Metadata:          metadata,
		Status:            string(i.Status),
		ResolvedAt:        i.ResolvedAt,
		ResolvedInRelease: optional(i.ResolvedInRelease),
		RegressedAt:       i.RegressedAt,
		FirstSeenAt:       i.FirstSeenAt,
		LastSeenAt:        i.LastSeenAt,
		Events:            i.TimesSeen,
		Users:             i.UsersSeen,
		FirstRelease:      optional(i.FirstRelease),
		LastRelease:       optional(i.LastRelease),
		Stats24h:          make([]int64, 24),
	}
}

const (
	hoursIn30Days = 30 * 24
	hoursIn14Days = 14 * 24
	newIssueDays  = 7
)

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
	Issues     []issueJSON `json:"issues"`
	NextCursor *string     `json:"next_cursor"`
	// Counts are how many issues match the other filters in each status; only on the first
	// page.
	Counts map[store.IssueStatus]int64 `json:"counts,omitempty"`
}

var issueLevels = []string{"fatal", "error", "warning", "info", "debug"}

var issuePriorities = []store.IssuePriority{store.PriorityHigh, store.PriorityMedium, store.PriorityLow}

func validPriority(p string) bool { return slices.Contains(issuePriorities, store.IssuePriority(p)) }

var issueStatuses = []store.IssueStatus{store.IssueUnresolved, store.IssueResolved, store.IssueIgnored}

func validStatus(s string) bool { return slices.Contains(issueStatuses, store.IssueStatus(s)) }

// listIssues serves a page of the organization's issues. Query parameters: project (a slug,
// repeatable), status (unresolved by default, or resolved, ignored or all), priority (high,
// medium or low, repeatable; any by default), level (fatal, error, warning, info or debug,
// repeatable; any by default), query (text in the title or
// culprit), sort (last_seen, first_seen, events or users), cursor and limit.
func (a *API) listIssues(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	params := r.URL.Query()
	f := fieldErrors{}
	filter := store.IssueFilter{
		OrganizationID: m.ID,
		Status:         store.IssueUnresolved,
		Query:          params.Get("query"),
		Sort:           store.IssueSort(params.Get("sort")),
		Cursor:         params.Get("cursor"),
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
	projects, err := a.store.Projects(r.Context(), m.ID)
	if err != nil {
		return err
	}
	byID := map[int64]store.Project{}
	for _, p := range projects {
		byID[p.ID] = p
	}
	for _, slug := range params["project"] {
		i := slices.IndexFunc(projects, func(p store.Project) bool { return p.Slug == slug })
		if i < 0 {
			f["project"] = "No project with this URL in the organization."
			continue
		}
		filter.ProjectIDs = append(filter.ProjectIDs, projects[i].ID)
	}
	if err := f.err(); err != nil {
		return err
	}

	page, err := a.store.ListIssues(r.Context(), filter)
	if errors.Is(err, store.ErrBadCursor) {
		return invalid(fieldErrors{"cursor": "This page no longer exists; start from the first page."})
	}
	if err != nil {
		return err
	}
	out := issuePageJSON{Issues: make([]issueJSON, 0, len(page.Issues)), NextCursor: optional(page.NextCursor)}
	if filter.Cursor == "" {
		counts, err := a.store.CountIssues(r.Context(), filter)
		if err != nil {
			return err
		}
		out.Counts = map[store.IssueStatus]int64{}
		for _, s := range issueStatuses {
			out.Counts[s] = counts[s]
		}
	}
	for _, i := range page.Issues {
		out.Issues = append(out.Issues, toIssue(i, byID[i.ProjectID]))
	}
	if err := a.addStats(r, out.Issues, false); err != nil {
		return err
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

func (a *API) writeIssue(w http.ResponseWriter, r *http.Request, i store.Issue) error {
	p, err := a.store.ProjectByID(r.Context(), i.ProjectID)
	if err != nil {
		return err
	}
	out := []issueJSON{toIssue(i, p)}
	if err := a.addStats(r, out, true); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out[0])
	return nil
}

func (a *API) getIssue(w http.ResponseWriter, r *http.Request, _ store.Membership, i store.Issue) error {
	return a.writeIssue(w, r, i)
}

// updateIssueRequest changes status, priority or both; a field left out stays as it is.
type updateIssueRequest struct {
	Status string `json:"status"`
	// ResolvedInRelease, with status resolved, keeps events from older releases from
	// reopening the issue.
	ResolvedInRelease string `json:"resolved_in_release"`
	Priority          string `json:"priority"`
}

func (req updateIssueRequest) check(f fieldErrors) {
	if req.Status == "" && req.Priority == "" {
		f["status"] = "Give a status, a priority or both."
	}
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
}

func (req updateIssueRequest) change() store.IssueChange {
	return store.IssueChange{
		Status:            store.IssueStatus(req.Status),
		ResolvedInRelease: strings.TrimSpace(req.ResolvedInRelease),
		Priority:          store.IssuePriority(req.Priority),
	}
}

func (a *API) updateIssue(w http.ResponseWriter, r *http.Request, m store.Membership, i store.Issue) error {
	var req updateIssueRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	req.check(f)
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
	return a.writeIssue(w, r, i)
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
	req.check(f)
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
	Position int64        `json:"position"`
	Total    int64        `json:"total"`
	Event    *event.Event `json:"event"`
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
		OlderID: optional(e.Older), NewerID: optional(e.Newer), Position: e.Position, Total: e.Total, Event: decoded,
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
