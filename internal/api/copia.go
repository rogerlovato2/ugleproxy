package api

import (
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/publicar"
	"ugleproxy/internal/resposta"
)

func (p *painel) situacaoCopia(w http.ResponseWriter, _ *http.Request) {
	resposta.JSON(w, http.StatusOK, p.Copia.Situacao())
}

func (p *painel) baixarCopia(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Atual string `json:"atual"`
		Senha string `json:"senha_copia"`
	}
	if !ler(w, r, &c) {
		return
	}
	esperarMais(w)
	if err := p.Acesso.AutorizarCopia(r.Context(), c.Atual, c.Senha, ipDe(r)); err != nil {
		falhar(w, r, err)
		return
	}
	comecou := false
	err := p.Copia.Baixar(r.Context(), c.Senha, func(nome string, faltando []string) (io.Writer, error) {
		// Antes do primeiro byte: cortar a conexão no fim não esconde quem baixou.
		alvo := nome
		if len(faltando) > 0 {
			alvo += ", sem o certificado de " + strings.Join(faltando, " ")
		}
		if err := p.DB.Registrar(r.Context(), dados.CopiaBaixada, alvo); err != nil {
			return nil, err
		}
		comecou = true
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": nome}))
		return semPressa{w}, nil
	})
	if err == nil {
		return
	}
	if !comecou {
		falhar(w, r, err)
		return
	}
	if r.Context().Err() == nil {
		log.Printf("a cópia parou no meio do download: %v", err)
	}
	// O status já foi. Só derrubar a conexão diz ao navegador que faltou um pedaço.
	panic(http.ErrAbortHandler)
}

// semPressa dá um prazo a cada pedaço: um arquivo grande demora, uma conexão parada não segura
// a vaga.
type semPressa struct{ http.ResponseWriter }

func (s semPressa) Write(b []byte) (int, error) {
	// Só falha em teste sem conexão de verdade.
	_ = http.NewResponseController(s.ResponseWriter).SetWriteDeadline(time.Now().Add(time.Minute))
	return s.ResponseWriter.Write(b)
}

// somarFalhaDaCopia avisa no resumo, só para quem pode resolver.
func (p *painel) somarFalhaDaCopia(g *publicar.Geral, papel dados.Papel) {
	f := p.Copia.UltimaFalha()
	if f == nil || papel != dados.Administrador {
		return
	}
	g.Estado = publicar.GeralAtencao
	g.Problemas = append(g.Problemas, publicar.Problema{Tipo: "copia", Causa: f.Causa})
}
