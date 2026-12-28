package web

import "embed"

// Idiomas tem as traduções do texto que nasce no Go, as mesmas que a tela usa.
//
//go:embed idiomas
var Idiomas embed.FS
