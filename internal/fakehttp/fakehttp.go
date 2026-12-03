// Package fakehttp é um servidor HTTP falso para os testes: faz o papel da Meta, do Telegram e do
// agents, grava cada chamada e responde o que o teste combinou para "MÉTODO caminho".
package fakehttp

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

type Call struct {
	Header http.Header
	Query  string
	Body   []byte
}

type answer struct {
	status int
	body   string
}

type Server struct {
	*httptest.Server
	mu      sync.Mutex
	answers map[string][]answer // a última resposta da fila se repete
	calls   map[string][]Call
	order   []string // "MÉTODO caminho" na ordem em que chegaram
}

func New(t *testing.T) *Server {
	s := &Server{answers: map[string][]answer{}, calls: map[string][]Call{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.calls[key] = append(s.calls[key], Call{Header: r.Header.Clone(), Query: r.URL.RawQuery, Body: body})
		s.order = append(s.order, key)
		reply := answer{http.StatusOK, "{}"}
		if queue := s.answers[key]; len(queue) > 0 {
			reply = queue[0]
			if len(queue) > 1 {
				s.answers[key] = queue[1:]
			}
		}
		s.mu.Unlock()
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, reply.body)
	}))
	t.Cleanup(s.Close)
	return s
}

// On combina a resposta para "MÉTODO caminho"; várias chamadas formam uma fila.
func (s *Server) On(key string, status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[key] = append(s.answers[key], answer{status, body})
}

func (s *Server) Calls(key string) []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[key]
}

func (s *Server) Order() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.order...)
}
