package config

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// TestDocsListEverySetting keeps the configuration page in step with what Load reads.
func TestDocsListEverySetting(t *testing.T) {
	var read []string
	if _, err := Load(func(k string) string { read = append(read, k); return "" }); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile("../../docs/src/content/docs/self-hosting/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	documented := regexp.MustCompile("`(TRACELET_[A-Z0-9_]+)`").FindAllStringSubmatch(string(page), -1)
	var listed []string
	for _, m := range documented {
		listed = append(listed, m[1])
	}
	for _, k := range read {
		if !slices.Contains(listed, k) {
			t.Errorf("docs/src/content/docs/self-hosting/configuration.md does not describe %s", k)
		}
	}
	for _, k := range listed {
		if !slices.Contains(read, k) {
			t.Errorf("docs/src/content/docs/self-hosting/configuration.md describes %s, which Tracelet does not read", k)
		}
	}
}
