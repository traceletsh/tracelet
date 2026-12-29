package artifact

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/tracelet-sh/tracelet/internal/store"
)

// File types sentry-cli and the bundler plugins put in bundles.
const (
	TypeSource         = "source"
	TypeMinifiedSource = store.FileMinifiedSource
	TypeSourceMap      = store.FileSourceMap
)

const maxManifestSize = 16 << 20

// manifest is the manifest.json of an artifact bundle. Uploaders differ in how they lay out
// the archive, so files are found by the manifest's keys, never by a fixed path.
type manifest struct {
	Files   map[string]manifestFile `json:"files"`
	DebugID string                  `json:"debug_id"`
	Release string                  `json:"release"`
	Dist    string                  `json:"dist"`
}

type manifestFile struct {
	URL     string            `json:"url"`
	Type    string            `json:"type"`
	Headers map[string]string `json:"headers"`
}

// header looks a header up whatever its case: sentry-cli 2 writes sourcemap, sentry-cli 4
// and the bundler plugins write Sourcemap.
func (f manifestFile) header(name string) string {
	for k, v := range f.Headers {
		if strings.EqualFold(k, name) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

var debugIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}$`)

// NormalizeDebugID returns a debug ID in the lowercase, hyphenated form events carry, or ""
// for anything that is not one.
func NormalizeDebugID(id string) string {
	id = strings.TrimSpace(id)
	if !debugIDPattern.MatchString(id) {
		return ""
	}
	id = strings.ToLower(strings.ReplaceAll(id, "-", ""))
	return id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
}

func parseManifest(data []byte) (manifest, error) {
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("manifest.json is not valid JSON: %w", err)
	}
	if len(m.Files) == 0 {
		return m, errors.New("manifest.json lists no files")
	}
	return m, nil
}
