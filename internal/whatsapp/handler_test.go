package whatsapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
	"github.com/DaviAlcanfor/sotaque-channels/internal/fakehttp"
)

const reply = `{"text": "Nice! What did you do?", "corrections": [{"original": "I go", "corrected": "I went", "explanation_pt": "Passado de go é went."}]}`

func textSent(t *testing.T, b *fakehttp.Server) string {
	t.Helper()
	sent := sentJSON(t, b)
	return sent[len(sent)-1]["text"].(map[string]any)["body"].(string)
}

func TestTextFlowFormatsTheCorrection(t *testing.T) {
	b := newBackend(t)
	b.On("POST /v1/conversations/"+to+"/messages", 200, reply)

	newTestHandler(b).Handle(context.Background(), textMessage("I go to school yesterday"))

	call := b.Calls("POST /v1/conversations/" + to + "/messages")[0]
	if string(call.Body) != `{"text":"I go to school yesterday"}` || call.Header.Get("X-Internal-Key") != "internal-test" {
		t.Fatalf("chamada ao agents: %s %v", call.Body, call.Header)
	}
	if got := b.Calls(messages)[0].Header.Get("Authorization"); got != "Bearer meta-token" {
		t.Fatalf("Authorization = %q", got)
	}
	want := "✏️ *Correções*\n• \"I go\" → \"*I went*\"\n  _Passado de go é went._\n\nNice! What did you do?"
	if got := textSent(t, b); got != want {
		t.Fatalf("texto:\n%s\nesperado:\n%s", got, want)
	}
}

func TestAudioFlowDownloadsTranscribesAndSendsVoice(t *testing.T) {
	b := newBackend(t)
	b.On("GET /v23.0/MEDIA1", 200, `{"url": "`+b.URL+`/download/audio.oga"}`)
	b.On("GET /download/audio.oga", 200, "OGGDATA")
	voice := base64.StdEncoding.EncodeToString([]byte("AUD"))
	b.On("POST /v1/conversations/"+to+"/audio", 200, `{"text": "Nice!", "transcript": "I go to school", "audio_ogg_b64": "`+voice+`"}`)
	b.On(media, 200, `{"id": "UP1"}`)
	m := Message{From: to, ID: "wamid.AUDIO1", Type: "audio"}
	m.Audio = &struct {
		ID string `json:"id"`
	}{ID: "MEDIA1"}

	newTestHandler(b).Handle(context.Background(), m)

	if got := b.Calls("GET /download/audio.oga")[0].Header.Get("Authorization"); got != "Bearer meta-token" {
		t.Fatalf("download sem o token: %q", got)
	}
	if !bytes.Contains(b.Calls("POST /v1/conversations/" + to + "/audio")[0].Body, []byte("OGGDATA")) {
		t.Fatal("o áudio não chegou ao agents")
	}
	if !bytes.Contains(b.Calls(media)[0].Body, []byte("AUD")) {
		t.Fatal("a voz não foi enviada para a Meta")
	}
	sent := sentJSON(t, b)
	if !strings.HasPrefix(sent[0]["text"].(map[string]any)["body"].(string), "🎧 _Entendi:_ I go to school") {
		t.Fatalf("primeira mensagem: %v", sent[0])
	}
	if sent[1]["type"] != "audio" || sent[1]["audio"].(map[string]any)["id"] != "UP1" {
		t.Fatalf("segunda mensagem: %v", sent[1])
	}
}

func TestVoiceCommandUpdatesThePreferenceWithoutTheTutor(t *testing.T) {
	b := newBackend(t)

	newTestHandler(b).Handle(context.Background(), textMessage("/voz on"))

	if got := string(b.Calls("PATCH /v1/learners/" + to + "/preferences")[0].Body); got != `{"voice_replies":true}` {
		t.Fatalf("preferência: %s", got)
	}
	if !strings.Contains(textSent(t, b), "ligadas") {
		t.Fatal("sem confirmação para o aluno")
	}
	if len(b.Calls("POST /v1/conversations/"+to+"/messages")) != 0 {
		t.Fatal("/voz não deveria passar pelo tutor")
	}
}

func TestProgressIsFormattedByTheGateway(t *testing.T) {
	b := newBackend(t)
	b.On("GET /v1/learners/"+to+"/progress", 200, `{"language_label": "🇫🇷 Francês", "level": "A1", "streak_days": 2, "mistakes_by_category": {"grammar": 3}, "next_goal": "dominar o passado"}`)

	newTestHandler(b).Handle(context.Background(), textMessage("/progresso"))

	text := textSent(t, b)
	for _, want := range []string{"Streak: 2", "grammar: 3", "dominar o passado", "Idioma: 🇫🇷 Francês"} {
		if !strings.Contains(text, want) {
			t.Fatalf("faltou %q em:\n%s", want, text)
		}
	}
}

func TestLanguageCommandGoesToTheAgent(t *testing.T) {
	b := newBackend(t)
	b.On("POST /v1/conversations/"+to+"/messages", 200, `{"text": "Idioma ativo: 🇨🇳 Chinês (mandarim)."}`)

	newTestHandler(b).Handle(context.Background(), textMessage("/idioma zh"))

	if got := string(b.Calls("POST /v1/conversations/" + to + "/messages")[0].Body); got != `{"text":"/idioma zh"}` {
		t.Fatalf("agents recebeu %s", got)
	}
	if !strings.Contains(textSent(t, b), "Chinês") {
		t.Fatal("resposta não entregue")
	}
}

func TestAgentFailureSendsAFriendlyError(t *testing.T) {
	b := newBackend(t)
	b.On("POST /v1/conversations/"+to+"/messages", 500, "")

	newTestHandler(b).Handle(context.Background(), textMessage("I go"))

	if !strings.Contains(textSent(t, b), "problema") {
		t.Fatal("o aluno ficou sem resposta")
	}
}

func TestAlphabetImagesGoBeforeTheTextWithCaptions(t *testing.T) {
	b := newBackend(t)
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNGDATA"))
	b.On("POST /v1/conversations/"+to+"/messages", 200, `{"text": "📖 Símbolos 1–2 de 28", "images": [{"png_b64": "`+png+`", "caption": "ا alif"}, {"png_b64": "`+png+`", "caption": "ب bā"}]}`)
	b.On(media, 200, `{"id": "IMG"}`)

	newTestHandler(b).Handle(context.Background(), textMessage("/alfabeto"))

	upload := b.Calls(media)[0].Body
	if !bytes.Contains(upload, []byte("\x89PNGDATA")) || !bytes.Contains(upload, []byte("image/png")) {
		t.Fatal("upload da imagem incompleto")
	}
	sent := sentJSON(t, b)
	types := []any{sent[0]["type"], sent[1]["type"], sent[2]["type"]}
	if types[0] != "image" || types[1] != "image" || types[2] != "text" {
		t.Fatalf("ordem: %v", types)
	}
	if sent[0]["image"].(map[string]any)["caption"] != "ا alif" || sent[1]["image"].(map[string]any)["caption"] != "ب bā" {
		t.Fatalf("legendas: %v %v", sent[0], sent[1])
	}
}

func TestAnkiDeckIsSentAsADocument(t *testing.T) {
	b := newBackend(t)
	deck := base64.StdEncoding.EncodeToString([]byte("PKDECK"))
	b.On("POST /v1/conversations/"+to+"/messages", 200, `{"text": "📦 Baralho exportado!", "files": [{"filename": "sotaque-fr.apkg", "mime": "application/octet-stream", "data_b64": "`+deck+`", "caption": "12 cartões"}]}`)
	b.On(media, 200, `{"id": "DOC"}`)

	newTestHandler(b).Handle(context.Background(), textMessage("/anki"))

	if !bytes.Contains(b.Calls(media)[0].Body, []byte("PKDECK")) {
		t.Fatal("baralho não enviado")
	}
	sent := sentJSON(t, b)
	doc, _ := json.Marshal(sent[len(sent)-1]["document"])
	if string(doc) != `{"caption":"12 cartões","filename":"sotaque-fr.apkg","id":"DOC"}` {
		t.Fatalf("documento: %s", doc)
	}
}

func TestProactiveFallsBackToTheTemplateWhenTheWindowIsClosed(t *testing.T) {
	b := newBackend(t)
	b.On(messages, 400, `{"error": {"code": 131047, "message": "Re-engagement"}}`)
	b.On(messages, 200, `{}`)

	if err := newTestHandler(b).DeliverProactive(context.Background(), to, agent.Reply{Text: "Missão!"}); err != nil {
		t.Fatal(err)
	}
	last := sentJSON(t, b)[1]
	template, _ := json.Marshal(last["template"])
	if last["type"] != "template" || string(template) != `{"language":{"code":"pt_BR"},"name":"estudo_lembrete"}` {
		t.Fatalf("template: %v", last)
	}
}

func TestProactiveDoesNotHideOtherMetaErrors(t *testing.T) {
	b := newBackend(t)
	b.On(messages, 400, `{"error": {"code": 100}}`)

	err := newTestHandler(b).DeliverProactive(context.Background(), to, agent.Reply{Text: "Missão!"})

	var metaErr MetaError
	if !errors.As(err, &metaErr) || metaErr.Code != 100 || metaErr.Status != http.StatusBadRequest {
		t.Fatalf("erro = %v", err)
	}
}

func TestProgressShowsTheAlphabetOnlyWhenPresent(t *testing.T) {
	base := agent.Progress{LanguageLabel: "🇨🇳 Chinês", Level: "A1", NextGoal: "x"}
	if !strings.Contains(FormatProgress(agent.Progress{AlphabetProgress: "6/24", LanguageLabel: base.LanguageLabel, Level: "A1", NextGoal: "x"}), "Alfabeto: 6/24") {
		t.Fatal("faltou o alfabeto")
	}
	if strings.Contains(FormatProgress(base), "Alfabeto") {
		t.Fatal("alfabeto sem progresso não deveria aparecer")
	}
}

func TestMistakesAreSortedByCountThenName(t *testing.T) {
	p := agent.Progress{MistakesByCategory: map[string]int{"vocabulary": 2, "grammar": 5, "spelling": 2}}
	if !strings.Contains(FormatProgress(p), "• grammar: 5\n• spelling: 2\n• vocabulary: 2") {
		t.Fatalf("ordem errada:\n%s", FormatProgress(p))
	}
}

func TestPlainReplyIsJustTheText(t *testing.T) {
	if got := FormatReply(agent.Reply{Text: "Hi"}); got != "Hi" {
		t.Fatalf("got %q", got)
	}
}
