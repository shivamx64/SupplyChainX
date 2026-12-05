package migrations

import "embed"

// FS contains the SQL migrations embedded into every binary that needs them.
//
//go:embed *.sql
var FS embed.FS
