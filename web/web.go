// Package web leva as telas dentro do programa. As de verdade, de web/dist, só entram com
// -tags telas, depois de "npm run build". Sem a marca vai uma página de aviso: web/dist não
// fica no repositório e o go build não pode depender dele.
package web

import "io/fs"

// Telas tem index.html na raiz.
func Telas() fs.FS {
	telas, err := fs.Sub(arquivos, pasta)
	if err != nil {
		panic(err) // só com o nome da pasta errado aqui
	}
	return telas
}
