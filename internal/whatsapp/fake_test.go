package whatsapp

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
)

const (
	to       = "5511999999999"
	messages = "POST /v23.0/1055/messages"
	media    = "POST /v23.0/1055/media"
)

var testConfig = Config{
	AccessToken: "meta-token", PhoneNumberID: "1055", AppSecret: "app-secret", VerifyToken: "verify-me",
	GraphVersion: "v23.0", NudgeTemplate: "estudo_lembrete", NudgeLanguage: "pt_BR",
	AllowedNumbers: map[string]bool{to: true}, InternalAPIKey: "internal-test",
}

type call struct {
	Header http.Header
	Body   []byte
}

type answer struct {
	status int
	body   string
}

// backend faz o papel da Graph API e do agents: grava as chamadas e responde por "MÉTODO caminho".
type backend struct {
	*httptest.Server
	mu      sync.Mutex
	answers map[string][]answer // a última resposta da fila se repete
	calls   map[string][]call
}

func newBackend(t *testing.T) *backend {
	b := &backend{answers: map[string][]answer{}, calls: map[string][]call{}}
	b.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		body, _ := io.ReadAll(r.Body)
		b.mu.Lock()
		b.calls[key] = append(b.calls[key], call{Header: r.Header.Clone(), Body: body})
		queue := b.answers[key]
		reply := answer{http.StatusOK, "{}"}
		if len(queue) > 0 {
			reply = queue[0]
			if len(queue) > 1 {
				b.answers[key] = queue[1:]
			}
		}
		b.mu.Unlock()
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, reply.body)
	}))
	t.Cleanup(b.Close)
	return b
}

func (b *backend) on(key string, status int, body string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.answers[key] = append(b.answers[key], answer{status, body})
}

func (b *backend) sent(key string) []call {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls[key]
}

// sentJSON decodifica as mensagens mandadas à Meta, na ordem.
func (b *backend) sentJSON(t *testing.T) []map[string]any {
	var out []map[string]any
	for _, c := range b.sent(messages) {
		var m map[string]any
		if err := json.Unmarshal(c.Body, &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func newTestHandler(b *backend) *Handler {
	return NewHandler(
		NewMeta(b.Client(), b.URL, testConfig),
		agent.New(b.Client(), b.URL, "internal-test"),
		slog.New(slog.DiscardHandler),
	)
}

func textMessage(body string) Message {
	m := Message{From: to, ID: "wamid.TEXT1", Type: "text"}
	m.Text = &struct {
		Body string `json:"body"`
	}{Body: body}
	return m
}
