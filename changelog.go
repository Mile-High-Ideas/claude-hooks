// Package claudehooks holds the repository's changelog, embedded so a binary
// can show the history of the version it was built as.
package claudehooks

import _ "embed"

// Changelog is CHANGELOG.md as it was when the binary was built. A release
// build has its own version at the top.
//
//go:embed CHANGELOG.md
var Changelog string
