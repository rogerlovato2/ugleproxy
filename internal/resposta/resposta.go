// Package resposta escreve os erros do painel no formato que as telas esperam.
package resposta

import (
	"encoding/json"
	"net/http"
)

// Erro diz a causa e o que fazer.
func Erro(w http.ResponseWriter, status int, erro, acao string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"erro": erro, "acao": acao})
}

// JSON escapa <, > e &: um texto hostil não vira página nem se o navegador errar o tipo.
func JSON(w http.ResponseWriter, status int, corpo any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(corpo)
}
