package ui

import _ "embed"

// IndexHTML is embedded directly into the single Unburn binary.
//
//go:embed index.html
var IndexHTML []byte
