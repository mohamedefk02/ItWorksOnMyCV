package migrations

import "embed"

// Files embeds all SQL migrations so the backend can run them without external tooling.
//
//go:embed *.sql
var Files embed.FS
