// Copyright 2026 Evermind Technologies s.r.o. Licensed under the PolyForm Shield License 1.0.0.

// Package mcpradar holds the version, the single source of truth for
// releases: VERSION = the section in CHANGELOG.md = the tag vX.Y.Z.
package mcpradar

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var version string

// Version of this build.
func Version() string { return strings.TrimSpace(version) }
