package whatsapp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
)

type recorder struct {
	mu        sync.Mutex
	handled   []string
	proactive []string
}

func (r *recorder) Handle(_ context.Context, m Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handled = append(r.handled, m.ID)
}

func (r *recorder) DeliverProactive(_ context.Context, to string, _ agent.Reply) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.proactive = append(r.proactive, to)
	return nil
}

func sign(body string) string {
	mac := hmac.New(sha256.New, []byte("app-secret"))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func payload(from string) string {
	return `{"entry": [{"changes": [{"value": {"messages": [{"from": "` + from + `", "id": "wamid.TEXT1", "type": "text", "text": {"body": "I go to school yesterday"}}]}}]}]}`
}

func do(t *testing.T, s *Server, method, target, body string, header map[string]string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, req)
	s.Wait() // as respostas rodam em segundo plano
	out, _ := io.ReadAll(rec.Body)
	return rec.Code, strings.TrimSpace(string(out))
}

func TestHandshakeEchoesTheChallenge(t *testing.T) {
	s := NewServer(testConfig, &recorder{})
	code, body := do(t, s, "GET", "/webhooks/whatsapp?hub.mode=subscribe&hub.verify_token=verify-me&hub.challenge=1158201444", "", nil)
	if code != 200 || body != "1158201444" {
		t.Fatalf("%d %q", code, body)
	}
	if code, _ := do(t, s, "GET", "/webhooks/whatsapp?hub.mode=subscribe&hub.verify_token=wrong&hub.challenge=1", "", nil); code != 403 {
		t.Fatalf("token errado deu %d", code)
	}
}

func TestMissingOrForgedSignatureIsRejected(t *testing.T) {
	r := &recorder{}
	s := NewServer(testConfig, r)
	body := payload(to)
	if code, _ := do(t, s, "POST", "/webhooks/whatsapp", body, nil); code != 401 {
		t.Fatalf("sem assinatura deu %d", code)
	}
	forged := map[string]string{"X-Hub-Signature-256": "sha256=" + strings.Repeat("0", 64)}
	if code, _ := do(t, s, "POST", "/webhooks/whatsapp", body, forged); code != 401 {
		t.Fatalf("assinatura falsa deu %d", code)
	}
	if len(r.handled) != 0 {
		t.Fatal("mensagem não assinada foi processada")
	}
}

func TestAllowlistedMessageIsAcceptedOnceAndDeduplicated(t *testing.T) {
	r := &recorder{}
	s := NewServer(testConfig, r)
	body := payload(to)
	signed := map[string]string{"X-Hub-Signature-256": sign(body)}

	_, first := do(t, s, "POST", "/webhooks/whatsapp", body, signed)
	_, second := do(t, s, "POST", "/webhooks/whatsapp", body, signed)

	if first != `{"status":"accepted"}` || second != `{"status":"ignored"}` {
		t.Fatalf("%s / %s", first, second)
	}
	if len(r.handled) != 1 || r.handled[0] != "wamid.TEXT1" {
		t.Fatalf("processadas: %v", r.handled)
	}
}

func TestNumberOutsideTheAllowlistIsIgnored(t *testing.T) {
	r := &recorder{}
	s := NewServer(testConfig, r)
	body := payload("5500000000000")

	_, out := do(t, s, "POST", "/webhooks/whatsapp", body, map[string]string{"X-Hub-Signature-256": sign(body)})

	if out != `{"status":"ignored"}` || len(r.handled) != 0 {
		t.Fatalf("%s %v", out, r.handled)
	}
}

func TestOldBrazilianNumberMatchesTheAllowlist(t *testing.T) {
	r := &recorder{}
	s := NewServer(testConfig, r)
	body := payload("551199999999") // sem o nono dígito

	do(t, s, "POST", "/webhooks/whatsapp", body, map[string]string{"X-Hub-Signature-256": sign(body)})

	if len(r.handled) != 1 {
		t.Fatal("número antigo não casou com a allowlist")
	}
}

func TestOutboundNeedsTheKeyAndTheAllowlist(t *testing.T) {
	r := &recorder{}
	s := NewServer(testConfig, r)
	body := func(user string) string {
		b, _ := json.Marshal(map[string]any{"user_id": user, "reply": map[string]string{"text": "Mission!"}})
		return string(b)
	}
	key := map[string]string{"X-Internal-Key": "internal-test"}

	if code, _ := do(t, s, "POST", "/outbound", body(to), nil); code != http.StatusUnauthorized {
		t.Fatalf("sem chave deu %d", code)
	}
	if code, _ := do(t, s, "POST", "/outbound", body("5500000000000"), key); code != http.StatusForbidden {
		t.Fatalf("fora da allowlist deu %d", code)
	}
	if code, _ := do(t, s, "POST", "/outbound", body(to), key); code != 200 {
		t.Fatalf("válido deu %d", code)
	}
	if len(r.proactive) != 1 || r.proactive[0] != to {
		t.Fatalf("proativas: %v", r.proactive)
	}
}
