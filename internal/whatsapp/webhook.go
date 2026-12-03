package whatsapp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

// Message é uma mensagem recebida no webhook da Cloud API. `statuses` são ignorados.
type Message struct {
	From string `json:"from"` // wa_id: só dígitos, sem "+"
	ID   string `json:"id"`   // wamid.…
	Type string `json:"type"`
	Text *struct {
		Body string `json:"body"`
	} `json:"text"`
	Audio *struct {
		ID string `json:"id"` // media id: a URL de download sai de GET /{id}
	} `json:"audio"`
}

type Payload struct {
	Entry []struct {
		Changes []struct {
			Value struct {
				Messages []Message `json:"messages"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

func (p Payload) Messages() []Message {
	var out []Message
	for _, e := range p.Entry {
		for _, c := range e.Changes {
			out = append(out, c.Value.Messages...)
		}
	}
	return out
}

type Kind int

const (
	Unsupported Kind = iota
	Text
	Audio
)

func Classify(m Message) Kind {
	switch {
	case m.Type == "audio" && m.Audio != nil:
		return Audio
	case m.Type == "text" && m.Text != nil:
		return Text
	default:
		return Unsupported
	}
}

// ValidSignature confere o `X-Hub-Signature-256`: HMAC-SHA256 do corpo cru com o app secret.
func ValidSignature(appSecret string, body []byte, header string) bool {
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write(body)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return header != "" && hmac.Equal([]byte(header), []byte(expected))
}

// CanonicalNumber põe o nono dígito em números antigos do Brasil (55 + DDD + 8 dígitos),
// para casar com a allowlist e manter um só user_id por pessoa.
func CanonicalNumber(waID string) string {
	if len(waID) == 12 && waID[:2] == "55" {
		return waID[:4] + "9" + waID[4:]
	}
	return waID
}
