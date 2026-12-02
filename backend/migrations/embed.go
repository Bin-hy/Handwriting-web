package migrations

import "embed"

//go:embed license/*.sql handwriting/*.sql
var FS embed.FS
