package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// sessoes guarda em memória os tokens das sessões administrativas abertas.
// O cookie adm_auth carrega apenas um token aleatório; quem não passou pela
// senha não tem como adivinhá-lo. Reiniciar o serviço encerra as sessões.
type sessoes struct {
	mu      sync.Mutex
	tokens  map[string]time.Time
	duracao time.Duration
	agora   func() time.Time
}

func novasSessoes(duracao time.Duration) *sessoes {
	return &sessoes{
		tokens:  make(map[string]time.Time),
		duracao: duracao,
		agora:   time.Now,
	}
}

// criar abre uma sessão e devolve o token a ser gravado no cookie.
func (s *sessoes) criar() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)

	s.mu.Lock()
	defer s.mu.Unlock()
	agora := s.agora()
	for t, expira := range s.tokens {
		if !agora.Before(expira) {
			delete(s.tokens, t)
		}
	}
	s.tokens[token] = agora.Add(s.duracao)
	return token, nil
}

// valida indica se o token pertence a uma sessão aberta e ainda no prazo.
func (s *sessoes) valida(token string) bool {
	if token == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	expira, ok := s.tokens[token]
	if !ok {
		return false
	}
	if !s.agora().Before(expira) {
		delete(s.tokens, token)
		return false
	}
	return true
}

// encerrar invalida o token (logout).
func (s *sessoes) encerrar(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tokens, token)
}

// encerrarTodas invalida todas as sessões, usado quando a senha é redefinida.
func (s *sessoes) encerrarTodas() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens = make(map[string]time.Time)
}
