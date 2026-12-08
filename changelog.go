// Package tunetrail contains release material embedded in every binary distribution.
package tunetrail

import _ "embed"

// Changelog travels with the executable, including Docker and packaged releases.
//
//go:embed CHANGELOG.md
var Changelog string
