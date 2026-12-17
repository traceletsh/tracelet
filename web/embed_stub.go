//go:build !webui

// Package web embeds the built frontend when compiled with -tags webui (see `make build`).
// Without the tag, Dist returns nil so the Go code builds without running the frontend build.
package web

import "io/fs"

func Dist() fs.FS { return nil }
