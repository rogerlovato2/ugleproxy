//go:build !telas

package web

import "embed"

const pasta = "provisorio"

//go:embed provisorio
var arquivos embed.FS
