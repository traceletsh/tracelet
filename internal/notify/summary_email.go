package notify

import (
	"bytes"
	"html/template"
	"strconv"
	"strings"

	"github.com/tracelet-sh/tracelet/internal/store"
)

type summaryView struct {
	Org, Week, Headline, Counts string
	Sections                    []summarySection
	Projects                    []summaryProject
	IssuesURL, SettingsURL      string
}

type summarySection struct {
	Title string
	Items []summaryItem
	// More says how many are left out, linking to where they all are.
	More, MoreURL string
}

type summaryItem struct {
	ShortID, Title, URL, Events, Badge, Spark string
	Bars                                      []summaryBar
}

type summaryBar struct {
	Height int
	Color  string
}

type summaryProject struct{ Name, Line string }

func (s Summary) view() summaryView {
	w := s.Week
	v := summaryView{
		Org:         s.OrgName,
		Week:        weekLabel(w.Start, w.End),
		Headline:    "A quiet week: no events.",
		IssuesURL:   orgURL(s.PublicURL, s.OrgSlug, "issues?period=7d&sort=events"),
		SettingsURL: orgURL(s.PublicURL, s.OrgSlug, "settings/notifications"),
	}
	if w.Events > 0 {
		v.Headline = count(w.Events, "event", "events")
		if c := change(w.Events, w.PrevEvents); c != "" {
			v.Headline += ", " + c
		}
	}
	var counts []string
	if w.NewIssues > 0 {
		counts = append(counts, count(w.NewIssues, "new issue", "new issues"))
	}
	if w.Regressions > 0 {
		counts = append(counts, count(w.Regressions, "regression", "regressions"))
	}
	if w.Resolved > 0 {
		counts = append(counts, count(w.Resolved, "issue resolved", "issues resolved"))
	}
	v.Counts = strings.Join(counts, " · ")
	if v.Counts == "" {
		v.Counts = "No new issues, regressions or resolved issues."
	}

	shown := map[int64]bool{}
	if len(w.Open) > 0 {
		sec := s.section("Still open from this week", w.Open, w.OpenTotal, v.IssuesURL)
		v.Sections = append(v.Sections, sec)
		for _, is := range w.Open {
			shown[is.ID] = true
		}
	}
	var busiest []store.SummaryIssue
	for _, is := range w.Top {
		if !shown[is.ID] {
			busiest = append(busiest, is)
		}
	}
	if len(busiest) > 0 {
		v.Sections = append(v.Sections, s.section("Busiest issues", busiest, int64(len(busiest)), ""))
	}
	if len(s.Assigned) > 0 {
		v.Sections = append(v.Sections, s.section("Assigned to you", s.Assigned, s.AssignedTotal, v.IssuesURL))
	}
	if len(w.Projects) > 1 {
		for _, p := range w.Projects {
			line := count(p.Events, "event", "events")
			if c := change(p.Events, p.PrevEvents); c != "" {
				line += " (" + strings.TrimSuffix(c, " from the week before") + ")"
			}
			if p.NewIssues > 0 {
				line += " · " + count(p.NewIssues, "new issue", "new issues")
			}
			v.Projects = append(v.Projects, summaryProject{Name: p.Name, Line: line})
		}
	}
	return v
}

func (s Summary) section(title string, issues []store.SummaryIssue, total int64, moreURL string) summarySection {
	sec := summarySection{Title: title}
	for _, is := range issues {
		item := summaryItem{
			ShortID: strings.ToUpper(is.Project.Slug) + "-" + strconv.FormatInt(is.Number, 10),
			Title:   truncate(is.Title, 120),
			URL:     orgURL(s.PublicURL, s.OrgSlug, "issues/"+strconv.FormatInt(is.ID, 10)),
			Events:  count(is.Events, "event", "events"),
			Spark:   sparkline(is.Daily),
			Bars:    bars(is.Daily),
		}
		switch {
		case is.Regressed:
			item.Badge = "regressed"
		case is.New:
			item.Badge = "new"
		}
		sec.Items = append(sec.Items, item)
	}
	if left := total - int64(len(issues)); left > 0 && moreURL != "" {
		sec.Title += " (" + number(total) + ")"
		sec.More, sec.MoreURL = "and "+number(left)+" more", moreURL
	}
	return sec
}

// bars sizes a week of daily counts for the HTML email, where block characters render unevenly.
func bars(daily [7]int64) []summaryBar {
	var top int64
	for _, n := range daily {
		top = max(top, n)
	}
	out := make([]summaryBar, len(daily))
	for i, n := range daily {
		out[i] = summaryBar{Height: 2, Color: "#e4e4e7"}
		if n > 0 {
			out[i] = summaryBar{Height: max(3, int((n*16+top/2)/top)), Color: "#ec5500"}
		}
	}
	return out
}

func (s Summary) email() (subject, text, html string, err error) {
	v := s.view()
	subject = "[" + v.Org + "] Weekly summary for " + v.Week
	lines := []string{v.Org + " · " + v.Week, "", v.Headline, v.Counts}
	for _, sec := range v.Sections {
		lines = append(lines, "", sec.Title)
		for _, it := range sec.Items {
			line := "  " + it.ShortID + "  " + it.Title + "  " + it.Spark + "  " + it.Events
			if it.Badge != "" {
				line += "  " + it.Badge
			}
			lines = append(lines, line, "  "+it.URL)
		}
		if sec.More != "" {
			lines = append(lines, "  "+sec.More+": "+sec.MoreURL)
		}
	}
	if len(v.Projects) > 0 {
		lines = append(lines, "", "Projects")
		for _, p := range v.Projects {
			lines = append(lines, "  "+p.Name+": "+p.Line)
		}
	}
	lines = append(lines, "", "See the week's issues: "+v.IssuesURL, "", "--",
		"You get this summary every week as a member of "+v.Org+".",
		"Turn it off: "+v.SettingsURL)
	var buf bytes.Buffer
	if err := summaryHTML.Execute(&buf, v); err != nil {
		return "", "", "", err
	}
	return subject, strings.Join(lines, "\n") + "\n", buf.String(), nil
}

var summaryHTML = template.Must(template.New("summary").Parse(`<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"></head><body style="margin:0;padding:16px;background:#f6f6f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',sans-serif;color:#18181b">
<div style="max-width:600px;margin:0 auto;background:#fff;border:1px solid #e4e4e7;border-radius:8px;padding:20px">
<p style="margin:0 0 4px;font-size:13px;color:#71717a">{{.Org}} · Week of {{.Week}}</p>
<p style="margin:0 0 4px;font-size:20px;font-weight:600">{{.Headline}}</p>
<p style="margin:0 0 8px;font-size:14px;color:#52525b">{{.Counts}}</p>
{{range .Sections}}
<p style="margin:24px 0 8px;font-size:13px;font-weight:600;color:#18181b">{{.Title}}</p>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="border-collapse:collapse">
{{range .Items}}<tr>
<td style="padding:8px 0;border-top:1px solid #f0f0f1;vertical-align:top;word-break:break-word;overflow-wrap:anywhere">
<a href="{{.URL}}" style="color:#18181b;text-decoration:underline;text-decoration-color:#d4d4d8;text-underline-offset:3px;font-size:14px">{{.Title}}</a>
<div style="margin-top:2px;font-size:12px;color:#71717a"><span style="font-family:ui-monospace,Menlo,monospace">{{.ShortID}}</span>{{if .Badge}} · <span style="color:#ec5500">{{.Badge}}</span>{{end}}</div>
</td>
<td width="70" style="padding:8px 0 8px 12px;border-top:1px solid #f0f0f1;vertical-align:middle;white-space:nowrap" title="{{.Spark}}">{{range .Bars}}<span style="display:inline-block;width:6px;height:{{.Height}}px;margin-right:2px;background:{{.Color}};border-radius:1px;vertical-align:bottom"></span>{{end}}</td>
<td align="right" style="padding:8px 0 8px 12px;border-top:1px solid #f0f0f1;vertical-align:middle;font-size:13px;color:#52525b;white-space:nowrap">{{.Events}}</td>
</tr>{{end}}
</table>
{{if .More}}<p style="margin:6px 0 0;font-size:13px"><a href="{{.MoreURL}}" style="color:#52525b">{{.More}}</a></p>{{end}}
{{end}}
{{if .Projects}}
<p style="margin:24px 0 8px;font-size:13px;font-weight:600">Projects</p>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="border-collapse:collapse">
{{range .Projects}}<tr><td style="padding:6px 0;border-top:1px solid #f0f0f1;font-size:14px">{{.Name}}</td><td align="right" style="padding:6px 0;border-top:1px solid #f0f0f1;font-size:13px;color:#52525b">{{.Line}}</td></tr>{{end}}
</table>
{{end}}
<p style="margin:24px 0 0"><a href="{{.IssuesURL}}" style="display:inline-block;background:#18181b;color:#fff;text-decoration:none;font-size:14px;padding:8px 14px;border-radius:6px">See the week's issues</a></p>
</div>
<p style="max-width:600px;margin:16px auto 0;font-size:12px;color:#a1a1aa">You get this summary every week as a member of {{.Org}}. <a href="{{.SettingsURL}}" style="color:#a1a1aa">Turn it off</a></p>
</body></html>`))
