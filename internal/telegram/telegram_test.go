package telegram

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
	"github.com/DaviAlcanfor/sotaque-channels/internal/fakehttp"
)

const (
	token   = "123456:tg-bot-token"
	bot     = "/bot" + token
	user    = "tg:123456789"
	chat    = int64(123456789)
	message = "POST " + bot + "/sendMessage"
)

const reply = `{"text": "Nice! What did you do?", "corrections": [{"original": "I go", "corrected": "I went", "explanation_pt": "Passado de go é went."}]}`

var testConfig = Config{
	BotToken: token, WebhookSecret: "tg-hook-secret", AllowedChats: map[int64]bool{chat: true},
	InternalAPIKey: "internal-test",
}

func fixture(t *testing.T, name string, change func(*Update)) Update {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var u Update
	if err := json.Unmarshal(raw, &u); err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(&u)
	}
	return u
}

func withText(text string) func(*Update) { return func(u *Update) { u.Message.Text = text } }

func newHandler(b *fakehttp.Server) *Handler {
	return NewHandler(NewBot(b.Client(), b.URL, token), agent.New(b.Client(), b.URL, "internal-test"), slog.New(slog.DiscardHandler))
}

func lastText(t *testing.T, b *fakehttp.Server) string {
	t.Helper()
	calls := b.Calls(message)
	if len(calls) == 0 {
		t.Fatal("nenhuma mensagem enviada")
	}
	var sent struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(calls[len(calls)-1].Body, &sent)
	return sent.Text
}

func TestUserAndChatIDRoundTrip(t *testing.T) {
	if UserIDOf(chat) != user {
		t.Fatal(UserIDOf(chat))
	}
	if id, ok := ChatIDOf(user); !ok || id != chat {
		t.Fatal("ida e volta falhou")
	}
	for _, bad := range []string{"5511999999999", "tg:abc"} {
		if _, ok := ChatIDOf(bad); ok {
			t.Fatalf("%s não é do Telegram", bad)
		}
	}
}

func TestNormalizeCommandStripsTheBotMention(t *testing.T) {
	for in, want := range map[string]string{
		"/revisar@sotaque_bot": "/revisar", "/criadores@sotaque_bot valorant": "/criadores valorant", "hello@world": "hello@world",
	} {
		if got := NormalizeCommand(in); got != want {
			t.Fatalf("%q → %q", in, got)
		}
	}
}

func TestUpdatesAreClassified(t *testing.T) {
	if Classify(fixture(t, "incoming_text.json", nil)) != Text {
		t.Fatal("texto")
	}
	voice := fixture(t, "incoming_voice.json", nil)
	if id, name, _ := voice.Message.AudioFile(); Classify(voice) != Audio || id != "AwACAgIAAxkBAAIB" || name != "audio.ogg" {
		t.Fatal("nota de voz")
	}
	mp3 := fixture(t, "incoming_text.json", func(u *Update) {
		u.Message.Text = ""
		u.Message.Audio = &struct {
			FileID   string `json:"file_id"`
			FileName string `json:"file_name"`
		}{"FILE-MP3", "note.mp3"}
	})
	if id, name, _ := mp3.Message.AudioFile(); Classify(mp3) != Audio || id != "FILE-MP3" || name != "note.mp3" {
		t.Fatal("arquivo de áudio")
	}
	if Classify(Update{UpdateID: 1}) != Unsupported || Classify(fixture(t, "incoming_text.json", withText("   "))) != Unsupported {
		t.Fatal("vazio deveria ser ignorado")
	}
}

func TestTextFlowFormatsTheCorrectionInHTML(t *testing.T) {
	b := fakehttp.New(t)
	b.On("POST /v1/conversations/"+user+"/messages", 200, reply)

	newHandler(b).Handle(context.Background(), fixture(t, "incoming_text.json", nil))

	call := b.Calls("POST /v1/conversations/" + user + "/messages")[0]
	if string(call.Body) != `{"text":"I go to school yesterday"}` || call.Header.Get("X-Internal-Key") != "internal-test" {
		t.Fatalf("agents recebeu %s", call.Body)
	}
	want := "✏️ <b>Correções</b>\n• \"I go\" → \"<b>I went</b>\"\n  <i>Passado de go é went.</i>\n\nNice! What did you do?"
	if got := lastText(t, b); got != want {
		t.Fatalf("texto:\n%s", got)
	}
}

func TestVoiceFlowDownloadsTranscribesAndSendsVoice(t *testing.T) {
	b := fakehttp.New(t)
	b.On("GET "+bot+"/getFile", 200, `{"ok": true, "result": {"file_path": "voice/a.oga"}}`)
	b.On("GET /file"+bot+"/voice/a.oga", 200, "OGGDATA")
	voice := base64.StdEncoding.EncodeToString([]byte("AUD"))
	b.On("POST /v1/conversations/"+user+"/audio", 200, `{"text": "Nice!", "transcript": "I go to school", "audio_ogg_b64": "`+voice+`"}`)

	newHandler(b).Handle(context.Background(), fixture(t, "incoming_voice.json", nil))

	if q := b.Calls("GET " + bot + "/getFile")[0].Query; !strings.Contains(q, "file_id=AwACAgIAAxkBAAIB") {
		t.Fatalf("getFile: %s", q)
	}
	upload := b.Calls("POST /v1/conversations/" + user + "/audio")[0].Body
	if !bytes.Contains(upload, []byte("OGGDATA")) || !bytes.Contains(upload, []byte(`filename="audio.ogg"`)) {
		t.Fatal("áudio não chegou ao agents com o nome do arquivo")
	}
	if !strings.HasPrefix(lastText(t, b), "🎧 <i>Entendi:</i> I go to school") {
		t.Fatal(lastText(t, b))
	}
	if !bytes.Contains(b.Calls("POST " + bot + "/sendVoice")[0].Body, []byte("AUD")) {
		t.Fatal("voz não enviada")
	}
}

func TestVoiceCommandUpdatesThePreferenceWithoutTheTutor(t *testing.T) {
	b := fakehttp.New(t)

	newHandler(b).Handle(context.Background(), fixture(t, "incoming_text.json", withText("/voz@sotaque_bot on")))

	if got := string(b.Calls("PATCH /v1/learners/" + user + "/preferences")[0].Body); got != `{"voice_replies":true}` {
		t.Fatal(got)
	}
	if !strings.Contains(lastText(t, b), "ligadas") || len(b.Calls("POST /v1/conversations/"+user+"/messages")) != 0 {
		t.Fatal("/voz deveria responder direto, sem o tutor")
	}
}

func TestProgressIsFormattedByTheGateway(t *testing.T) {
	b := fakehttp.New(t)
	b.On("GET /v1/learners/"+user+"/progress", 200, `{"language_label": "🇫🇷 Francês", "level": "A1", "streak_days": 2, "mistakes_by_category": {"grammar": 3}, "next_goal": "dominar o passado"}`)

	newHandler(b).Handle(context.Background(), fixture(t, "incoming_text.json", withText("/progresso")))

	text := lastText(t, b)
	for _, want := range []string{"Streak: 2", "grammar: 3", "dominar o passado", "Idioma: 🇫🇷 Francês"} {
		if !strings.Contains(text, want) {
			t.Fatalf("faltou %q", want)
		}
	}
}

func TestAlphabetImagesGoBeforeTheTextWithCaptions(t *testing.T) {
	b := fakehttp.New(t)
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNGDATA"))
	b.On("POST /v1/conversations/"+user+"/messages", 200, `{"text": "📖 Símbolos 1–2 de 28", "images": [{"png_b64": "`+png+`", "caption": "ا alif"}, {"png_b64": "`+png+`", "caption": "ب bā"}]}`)

	newHandler(b).Handle(context.Background(), fixture(t, "incoming_text.json", withText("/alfabeto")))

	var sent []string
	for _, key := range b.Order() {
		if strings.HasPrefix(key, "POST "+bot) {
			sent = append(sent, strings.TrimPrefix(key, "POST "+bot+"/"))
		}
	}
	if !slices.Equal(sent, []string{"sendPhoto", "sendPhoto", "sendMessage"}) {
		t.Fatalf("ordem: %v", sent)
	}
	photos := b.Calls("POST " + bot + "/sendPhoto")
	if !bytes.Contains(photos[0].Body, []byte("\x89PNGDATA")) || !bytes.Contains(photos[0].Body, []byte("ا alif")) || !bytes.Contains(photos[1].Body, []byte("ب bā")) {
		t.Fatal("imagem ou legenda faltando")
	}
}

func TestAnkiDeckIsSentAsADocument(t *testing.T) {
	b := fakehttp.New(t)
	deck := base64.StdEncoding.EncodeToString([]byte("PKDECK"))
	b.On("POST /v1/conversations/"+user+"/messages", 200, `{"text": "📦 Baralho exportado!", "files": [{"filename": "sotaque-fr.apkg", "mime": "application/octet-stream", "data_b64": "`+deck+`", "caption": "12 cartões"}]}`)

	newHandler(b).Handle(context.Background(), fixture(t, "incoming_text.json", withText("/anki")))

	body := b.Calls("POST " + bot + "/sendDocument")[0].Body
	for _, want := range []string{"PKDECK", "sotaque-fr.apkg", "12 cartões"} {
		if !bytes.Contains(body, []byte(want)) {
			t.Fatalf("faltou %q no documento", want)
		}
	}
}

func TestAgentFailureSendsAFriendlyError(t *testing.T) {
	b := fakehttp.New(t)
	b.On("POST /v1/conversations/"+user+"/messages", 500, "")

	newHandler(b).Handle(context.Background(), fixture(t, "incoming_text.json", nil))

	if !strings.Contains(lastText(t, b), "problema") {
		t.Fatal("o aluno ficou sem resposta")
	}
}

func TestFormattingEscapesHTMLAndShowsTheAlphabetOnlyWhenPresent(t *testing.T) {
	if got := FormatReply(agent.Reply{Text: "A < B & C"}); got != "A &lt; B &amp; C" {
		t.Fatal(got)
	}
	base := agent.Progress{LanguageLabel: "🇨🇳 Chinês", Level: "A1", NextGoal: "x"}
	with := base
	with.AlphabetProgress = "6/24"
	if !strings.Contains(FormatProgress(with), "Alfabeto: 6/24") || strings.Contains(FormatProgress(base), "Alfabeto") {
		t.Fatal("alfabeto no progresso")
	}
}

func TestTheBotTokenNeverShowsUpInErrors(t *testing.T) {
	b := NewBot(http.DefaultClient, "http://127.0.0.1:1", token) // porta fechada: erro de rede com a URL

	err := b.SendText(context.Background(), chat, "oi")

	if err == nil || strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("erro = %v", err)
	}
}

func TestLongMessagesAreSplitByCharactersAtLineBreaks(t *testing.T) {
	text := strings.Repeat("é", 10) + "\n" + strings.Repeat("ç", 10)
	if got := splitChunks(text, 15); !slices.Equal(got, []string{strings.Repeat("é", 10), strings.Repeat("ç", 10)}) {
		t.Fatalf("%q", got)
	}
	if got := splitChunks(strings.Repeat("a", 20), 8); !slices.Equal(got, []string{"aaaaaaaa", "aaaaaaaa", "aaaa"}) {
		t.Fatalf("%q", got)
	}
	if got := splitChunks("curto", 4096); !slices.Equal(got, []string{"curto"}) {
		t.Fatalf("%q", got)
	}
}

// --- servidor ---

type recorder struct {
	mu        sync.Mutex
	handled   []int64
	delivered []int64
}

func (r *recorder) Handle(_ context.Context, u Update) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handled = append(r.handled, u.UpdateID)
}

func (r *recorder) Deliver(_ context.Context, chatID int64, _ agent.Reply) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.delivered = append(r.delivered, chatID)
	return nil
}

func post(t *testing.T, s *Server, target string, body any, header map[string]string) (int, string) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", target, bytes.NewReader(raw))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, req)
	s.Wait()
	out, _ := io.ReadAll(rec.Body)
	return rec.Code, strings.TrimSpace(string(out))
}

var hookAuth = map[string]string{"X-Telegram-Bot-Api-Secret-Token": "tg-hook-secret"}

func TestWebhookRejectsAMissingOrWrongSecret(t *testing.T) {
	r := &recorder{}
	s := NewServer(testConfig, r)
	update := fixture(t, "incoming_text.json", nil)
	for _, header := range []map[string]string{nil, {"X-Telegram-Bot-Api-Secret-Token": "errado"}} {
		if code, _ := post(t, s, "/webhooks/telegram", update, header); code != 401 {
			t.Fatalf("deu %d", code)
		}
	}
	if len(r.handled) != 0 {
		t.Fatal("update sem segredo foi processado")
	}
}

func TestWebhookAcceptsTheAllowlistOnceAndDeduplicates(t *testing.T) {
	r := &recorder{}
	s := NewServer(testConfig, r)
	update := fixture(t, "incoming_text.json", nil)

	_, first := post(t, s, "/webhooks/telegram", update, hookAuth)
	_, second := post(t, s, "/webhooks/telegram", update, hookAuth)

	if first != `{"status":"accepted"}` || second != `{"status":"duplicate"}` || !slices.Equal(r.handled, []int64{100001}) {
		t.Fatalf("%s %s %v", first, second, r.handled)
	}
}

func TestWebhookIgnoresChatsOutsideTheAllowlist(t *testing.T) {
	r := &recorder{}
	s := NewServer(testConfig, r)
	stranger := fixture(t, "incoming_text.json", func(u *Update) { u.Message.Chat.ID = 999999999 })

	if _, out := post(t, s, "/webhooks/telegram", stranger, hookAuth); out != `{"status":"ignored"}` || len(r.handled) != 0 {
		t.Fatal(out)
	}
}

func TestOutboundNeedsTheKeyAndTheAllowlist(t *testing.T) {
	r := &recorder{}
	s := NewServer(testConfig, r)
	body := func(id string) any {
		return map[string]any{"user_id": id, "reply": map[string]string{"text": "Mission!"}}
	}
	key := map[string]string{"X-Internal-Key": "internal-test"}

	if code, _ := post(t, s, "/outbound", body(user), nil); code != 401 {
		t.Fatalf("sem chave deu %d", code)
	}
	for _, invalid := range []string{"tg:999999999", "5511999999999"} {
		if code, _ := post(t, s, "/outbound", body(invalid), key); code != 403 {
			t.Fatalf("%s deu %d", invalid, code)
		}
	}
	if code, _ := post(t, s, "/outbound", body(user), key); code != 200 || !slices.Equal(r.delivered, []int64{chat}) {
		t.Fatalf("%d %v", code, r.delivered)
	}
}

func TestConfigParsesTheChatsAndRequiresTheToken(t *testing.T) {
	env := map[string]string{"TELEGRAM_BOT_TOKEN": token, "AGENT_API_URL": "https://a.test/", "INTERNAL_API_KEY": "k", "ALLOWED_CHAT_IDS": "123, 456"}
	cfg, err := LoadConfig(func(k string) string { return env[k] })
	if err != nil || !cfg.AllowedChats[123] || !cfg.AllowedChats[456] || cfg.APIURL != APIURL || cfg.AgentAPIURL != "https://a.test" {
		t.Fatalf("%+v %v", cfg, err)
	}
	env["ALLOWED_CHAT_IDS"] = "abc"
	if _, err := LoadConfig(func(k string) string { return env[k] }); err == nil {
		t.Fatal("chat_id inválido deveria falhar")
	}
}
