// Package migrations embeds the SQL files in the binary, so they do not need to be
// copied alongside it at run time.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
