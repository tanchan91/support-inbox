// Package knowledge embeds the shop's documents in the binary.
package knowledge

import "embed"

//go:embed *.md
var FS embed.FS
