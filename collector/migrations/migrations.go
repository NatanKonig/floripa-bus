// Package migrations embute os arquivos SQL no binário, para que o coletor
// aplique as migrações no boot sem depender de arquivos no disco.
package migrations

import "embed"

//go:embed *.sql
var Files embed.FS
