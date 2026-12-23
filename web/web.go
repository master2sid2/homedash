// Package web embeds the browser UI.
package web

import "embed"

// FS holds static/.
//
//go:embed static
var FS embed.FS
