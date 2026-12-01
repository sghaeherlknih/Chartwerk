// Package migrations embeds the SQL migration files into the backend binary, so the runtime
// image ships only the binary (database-migrations.md).
package migrations

import "embed"

// Files holds every migration. File names are "<UTC timestamp>_<title>.up.sql"; a file that has
// run outside a developer machine is never edited or deleted - corrections get a new file.
//
//go:embed *.sql
var Files embed.FS
