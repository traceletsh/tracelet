// Package golden compares test output with a file checked in next to the test. Run the tests
// with -update to rewrite the files, then review the diff.
package golden

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files with the output of the tests")

func Check(t testing.TB, path, got string) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // a path the test names
	if err != nil {
		t.Fatalf("%v; run the test with -update to create it", err)
	}
	if string(want) != got {
		t.Errorf("%s differs; run the test with -update and review the diff.\ngot:\n%s\nwant:\n%s", path, got, want)
	}
}
