package whatsapp

import (
	"encoding/json"
	"testing"
)

func first(t *testing.T, raw string) Message {
	t.Helper()
	var p Payload
	if err := json.Unmarshal([]byte(`{"entry": [{"changes": [{"value": {"messages": [`+raw+`]}}]}]}`), &p); err != nil {
		t.Fatal(err)
	}
	return p.Messages()[0]
}

func TestMessagesAreClassified(t *testing.T) {
	text := first(t, `{"from": "5511999999999", "id": "wamid.T", "type": "text", "text": {"body": "oi"}}`)
	if Classify(text) != Text || text.From != "5511999999999" || text.Text.Body != "oi" {
		t.Fatalf("texto: %+v", text)
	}
	if Classify(first(t, `{"from": "5511999999999", "id": "wamid.A", "type": "audio", "audio": {"id": "M1"}}`)) != Audio {
		t.Fatal("áudio não reconhecido")
	}
	if Classify(first(t, `{"from": "5511999999999", "id": "wamid.S", "type": "sticker"}`)) != Unsupported {
		t.Fatal("figurinha deveria ser ignorada")
	}
}

func TestStatusUpdatesCarryNoMessages(t *testing.T) {
	var p Payload
	_ = json.Unmarshal([]byte(`{"entry": [{"changes": [{"value": {"statuses": [{"id": "x", "status": "read"}]}}]}]}`), &p)
	if len(p.Messages()) != 0 {
		t.Fatal("status virou mensagem")
	}
}

func TestSignatureChecksTheRawBody(t *testing.T) {
	body := `{"a":1}`
	if !ValidSignature("app-secret", []byte(body), sign(body)) {
		t.Fatal("assinatura válida recusada")
	}
	if ValidSignature("app-secret", []byte(body+" "), sign(body)) || ValidSignature("app-secret", []byte(body), "") {
		t.Fatal("assinatura inválida aceita")
	}
}

func TestOldBrazilianNumbersGetTheNinthDigit(t *testing.T) {
	for in, want := range map[string]string{
		"551199999999": "5511999999999", "5511999999999": "5511999999999", "14155550100": "14155550100",
	} {
		if got := CanonicalNumber(in); got != want {
			t.Fatalf("%s → %s, esperado %s", in, got, want)
		}
	}
}

func TestConfigRequiresTheSecretsAndCanonicalizesTheAllowlist(t *testing.T) {
	env := map[string]string{
		"META_ACCESS_TOKEN": "t", "META_PHONE_NUMBER_ID": "1", "META_APP_SECRET": "s", "META_VERIFY_TOKEN": "v",
		"AGENT_API_URL": "https://agents.test/", "INTERNAL_API_KEY": "k", "ALLOWED_NUMBERS": " 551199999999, ",
	}
	cfg, err := LoadConfig(func(k string) string { return env[k] })
	if err != nil || !cfg.AllowedNumbers["5511999999999"] || cfg.AgentAPIURL != "https://agents.test" || cfg.GraphVersion != "v23.0" {
		t.Fatalf("%+v %v", cfg, err)
	}
	delete(env, "META_APP_SECRET")
	if _, err := LoadConfig(func(k string) string { return env[k] }); err == nil {
		t.Fatal("sem META_APP_SECRET deveria falhar")
	}
}
