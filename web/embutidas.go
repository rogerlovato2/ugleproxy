//go:build telas

package web

import "embed"

const pasta = "dist"

//go:embed all:dist
var arquivos embed.FS
