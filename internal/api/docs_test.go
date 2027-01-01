package api

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/traceletsh/tracelet/internal/golden"
	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/notify/verify"
)

// The docs show the guides the app serves, with placeholders where the app fills in a
// project's own values, so the two cannot drift apart.
const (
	docsDSN      = "https://<key>@tracelet.sh/<project id>"
	docsKey      = "<client key>"
	docsURL      = "https://tracelet.sh"
	docsService  = "my-service"
	docsOrg      = "<organization>"
	docsProject  = "<project>"
	docsCronPath = "https://tracelet.sh/api/<project id>/cron/nightly-report/<key>/"
)

func TestDocs(t *testing.T) {
	dir := filepath.Join("..", "..", "docs", "src", "generated")
	check := func(name, mdx string) {
		t.Helper()
		golden.Check(t, filepath.Join(dir, name), docsHeader+mdx)
	}

	check("sentry-sdks.mdx", guideTabs(sdkGuides(docsDSN), "sdk"))
	check("logs.mdx", guideTabs(logGuides(docsDSN), "sdk"))
	check("source-maps.mdx", guideTabs(sourceMapGuides(docsURL, docsOrg, docsProject), "uploader"))

	m := monitor.Monitor{
		Slug:       "nightly-report",
		Schedule:   &monitor.Schedule{Type: monitor.Crontab, Value: "0 3 * * *", Timezone: "UTC"},
		Margin:     5,
		MaxRuntime: 30,
	}
	check("crons.mdx", guideTabs(monitorGuides(m, docsDSN, docsCronPath), "sdk"))

	check("opentelemetry.mdx", guideTabs(otelGuides(otlpTransport{endpoint: docsURL}, docsKey, docsService), "otel-language"))

	var webhooks strings.Builder
	webhooks.WriteString("<Tabs syncKey=\"language\">\n")
	for _, s := range verify.Snippets() {
		webhooks.WriteString("<TabItem label=\"" + s.Label + "\">\n\n" + fence(s.Language, s.Code, "") + "\n</TabItem>\n")
	}
	webhooks.WriteString("</Tabs>\n")
	check("webhook-verify.mdx", webhooks.String())
}

const docsHeader = `{/* Generated from the guides the app serves: go test ./internal/api -run TestDocs -update */}
import { Steps, TabItem, Tabs } from '@astrojs/starlight/components'

`

func guideTabs(guides []setupGuideJSON, syncKey string) string {
	var b strings.Builder
	b.WriteString("<Tabs syncKey=\"" + syncKey + "\">\n")
	for _, g := range guides {
		b.WriteString("<TabItem label=\"" + g.Label + "\">\n\n<Steps>\n\n")
		for i, s := range g.Steps {
			b.WriteString(strconv.Itoa(i+1) + ". **" + mdxText(s.Title) + "**\n\n")
			if s.Description != "" {
				b.WriteString("   " + mdxText(s.Description) + "\n\n")
			}
			b.WriteString(fence(s.Language, s.Code, "   ") + "\n")
		}
		b.WriteString("</Steps>\n\n")
		if g.DocsURL != "" {
			b.WriteString("[SDK documentation](" + g.DocsURL + ")\n\n")
		}
		b.WriteString("</TabItem>\n")
	}
	b.WriteString("</Tabs>\n")
	return b.String()
}

func fence(language, code, indent string) string {
	lines := strings.Split(strings.TrimRight(code, "\n"), "\n")
	var b strings.Builder
	b.WriteString(indent + "```" + language + "\n")
	for _, l := range lines {
		if l == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(indent + l + "\n")
	}
	b.WriteString(indent + "```\n")
	return b.String()
}

// mdxText escapes what MDX would read as JSX in prose.
func mdxText(s string) string {
	return strings.NewReplacer("{", "\\{", "}", "\\}", "<", "&lt;", ">", "&gt;").Replace(s)
}
