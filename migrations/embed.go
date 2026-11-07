// Package migrations holds the SQL migrations, embedded into the binary.
// Files are applied in lexical order; name them NNNN_description.sql.
package migrations

import "embed"

// FS holds every *.sql migration in this directory.
//
//go:embed *.sql
var FS embed.FS
