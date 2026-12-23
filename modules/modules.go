// Package modules embeds the built-in widgets and plugins. They use exactly the
// same file format as the ones dropped into the data directory.
package modules

import "embed"

// FS holds widgets/, plugins/ and locales/.
//
//go:embed widgets plugins locales
var FS embed.FS
