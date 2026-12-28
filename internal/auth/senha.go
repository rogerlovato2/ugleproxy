package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	memoria      = 64 << 10 // KiB
	passadas     = 3
	paralelismo  = 1
	tamanhoSal   = 16
	tamanhoChave = 32
)

// calculos limita o argon2 no processo inteiro, porque cada um usa 64 MB.
var calculos = make(chan struct{}, 2)

var errHash = errors.New("o hash da senha no banco está danificado: redefina a senha no servidor")

func derivar(ctx context.Context, senha string, sal []byte, m, t uint32, p uint8, tamanho uint32) ([]byte, error) {
	select {
	case calculos <- struct{}{}:
		defer func() { <-calculos }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return argon2.IDKey([]byte(senha), sal, t, m, p, tamanho), nil
}

func gerarHash(ctx context.Context, senha string) (string, error) {
	sal := make([]byte, tamanhoSal)
	rand.Read(sal)
	chave, err := derivar(ctx, senha, sal, memoria, passadas, paralelismo, tamanhoChave)
	if err != nil {
		return "", err
	}
	return montarHash(sal, chave), nil
}

func montarHash(sal, chave []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, memoria, passadas, paralelismo,
		base64.RawStdEncoding.EncodeToString(sal), base64.RawStdEncoding.EncodeToString(chave))
}

// hashFalso custa o mesmo que o de verdade: entrar com um login que não existe não pode
// responder mais rápido.
var hashFalso = montarHash(make([]byte, tamanhoSal), make([]byte, tamanhoChave))

// conferirHash usa os parâmetros guardados, para uma mudança neles não invalidar a senha.
func conferirHash(ctx context.Context, senha, guardado string) (bool, error) {
	partes := strings.Split(guardado, "$")
	if len(partes) != 6 || partes[1] != "argon2id" || partes[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, errHash
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(partes[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false, errHash
	}
	sal, errSal := base64.RawStdEncoding.DecodeString(partes[4])
	chave, errChave := base64.RawStdEncoding.DecodeString(partes[5])
	// Zero faz o argon2 entrar em pânico e valor enorme esgota a memória.
	if errSal != nil || errChave != nil || len(sal) < tamanhoSal || len(chave) < tamanhoChave ||
		m > 4*memoria || t < 1 || t > 4*passadas || p < 1 || p > 4 {
		return false, errHash
	}
	veio, err := derivar(ctx, senha, sal, m, t, p, uint32(len(chave)))
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(veio, chave) == 1, nil
}
