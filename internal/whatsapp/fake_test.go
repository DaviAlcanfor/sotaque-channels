package whatsapp

import (
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
	"github.com/DaviAlcanfor/sotaque-channels/internal/fakehttp"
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

func newBackend(t *testing.T) *fakehttp.Server { return fakehttp.New(t) }

// sentJSON decodifica as mensagens mandadas à Meta, na ordem.
func sentJSON(t *testing.T, b *fakehttp.Server) []map[string]any {
	var out []map[string]any
	for _, c := range b.Calls(messages) {
		var m map[string]any
		if err := json.Unmarshal(c.Body, &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func newTestHandler(b *fakehttp.Server) *Handler {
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
