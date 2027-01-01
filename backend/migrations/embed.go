// Package migrations nhúng các file SQL vào binary, để lúc chạy không cần copy kèm.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
