// Package minimanager holds files from the repository root that are embedded
// into the binary.
package minimanager

import _ "embed"

// Changelog is the content of CHANGELOG.md.
//
//go:embed CHANGELOG.md
var Changelog []byte

// Repository is the project's home page.
const Repository = "https://github.com/burnacid/minio-manager"
