// Package docs embeds the documentation served by the UI and the MCP server.
package docs

import _ "embed"

// Widgets describes the widget and plugin file format.
//
//go:embed modules.md
var Widgets string
