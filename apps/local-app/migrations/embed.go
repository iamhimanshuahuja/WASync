// Package migrations embeds the local SQLite schema migrations.
// Files are applied in lexical order and recorded in schema_migrations.
// Never edit a released migration; add a new one.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
