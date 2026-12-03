package telegram

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
)

const (
	APIURL        = "https://api.telegram.org"
	textTimeout   = 15 * time.Second
	mediaTimeout  = 30 * time.Second
	PollTimeout   = 25 * time.Second
	maxTextRunes  = 4096
	maxCaptionLen = 1024
)

// StatusError é uma resposta fora de 2xx da Bot API.
type StatusError struct{ Code int }

func (e StatusError) Error() string { return fmt.Sprintf("telegram respondeu %d", e.Code) }

// Bot fala com a Bot API. O token vai na URL, então todo erro passa por redact antes de subir.
type Bot struct {
	http  *http.Client
	base  string
	token string
}

func NewBot(httpClient *http.Client, apiURL, token string) *Bot {
	return &Bot{http: httpClient, base: strings.TrimRight(apiURL, "/"), token: token}
}

func (b *Bot) SendText(ctx context.Context, chatID int64, text string) error {
	for _, chunk := range splitChunks(text, maxTextRunes) {
		body, _ := json.Marshal(map[string]any{"chat_id": chatID, "text": chunk, "parse_mode": "HTML"})
		if err := b.call(ctx, "sendMessage", "application/json", body, textTimeout, nil); err != nil {
			return err
		}
	}
	return nil
}

func (b *Bot) SendImage(ctx context.Context, chatID int64, image agent.Image) error {
	return b.upload(ctx, "sendPhoto", chatID, "photo", "symbol.png", "image/png", image.PNGBase64, image.Caption)
}

func (b *Bot) SendFile(ctx context.Context, chatID int64, file agent.File) error {
	return b.upload(ctx, "sendDocument", chatID, "document", file.Filename, file.Mime, file.DataBase64, file.Caption)
}

func (b *Bot) SendVoice(ctx context.Context, chatID int64, oggBase64 string) error {
	return b.upload(ctx, "sendVoice", chatID, "voice", "reply.ogg", "audio/ogg", oggBase64, "")
}

// Download baixa um arquivo recebido: getFile devolve o caminho, que vem em outra URL com o token.
func (b *Bot) Download(ctx context.Context, fileID string) ([]byte, error) {
	var file struct {
		Result struct {
			FilePath string `json:"file_path"`
		} `json:"result"`
	}
	if err := b.call(ctx, "getFile?file_id="+url.QueryEscape(fileID), "", nil, textTimeout, &file); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, mediaTimeout)
	defer cancel()
	target := b.base + "/file/bot" + b.token + "/" + strings.TrimLeft(file.Result.FilePath, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, b.redact(err)
	}
	resp, err := b.http.Do(req)
	if err != nil {
		return nil, b.redact(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, StatusError{resp.StatusCode}
	}
	return io.ReadAll(resp.Body)
}

func (b *Bot) DeleteWebhook(ctx context.Context) error {
	return b.call(ctx, "deleteWebhook", "application/json", []byte(`{"drop_pending_updates":false}`), textTimeout, nil)
}

// Updates faz long polling (só no modo local); offset 0 pega o que estiver pendente.
func (b *Bot) Updates(ctx context.Context, offset int64) ([]Update, error) {
	var resp struct {
		Result []Update `json:"result"`
	}
	method := fmt.Sprintf("getUpdates?timeout=%d", int(PollTimeout.Seconds()))
	if offset > 0 {
		method += "&offset=" + strconv.FormatInt(offset, 10)
	}
	err := b.call(ctx, method, "", nil, PollTimeout+textTimeout, &resp)
	return resp.Result, err
}

func (b *Bot) upload(ctx context.Context, method string, chatID int64, field, filename, mime, dataBase64, caption string) error {
	data, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		return err
	}

	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	_ = w.WriteField("chat_id", strconv.FormatInt(chatID, 10))
	if caption != "" {
		_ = w.WriteField("caption", truncateRunes(caption, maxCaptionLen))
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, filename))
	header.Set("Content-Type", mime)
	part, err := w.CreatePart(header)
	if err != nil {
		return err
	}
	if _, err := part.Write(data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return b.call(ctx, method, w.FormDataContentType(), form.Bytes(), mediaTimeout, nil)
}

func (b *Bot) call(ctx context.Context, method, contentType string, body []byte, timeout time.Duration, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpMethod := http.MethodGet
	if body != nil {
		httpMethod = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, httpMethod, b.base+"/bot"+b.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return b.redact(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := b.http.Do(req)
	if err != nil {
		return b.redact(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		_, _ = io.Copy(io.Discard, resp.Body)
		return StatusError{resp.StatusCode}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// redact tira o token dos erros de rede, que trazem a URL inteira.
func (b *Bot) redact(err error) error {
	if b.token == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), b.token, "[REDACTED]"))
}

// splitChunks corta o texto no limite do Telegram, de preferência numa quebra de linha ou espaço.
func splitChunks(text string, limit int) []string {
	runes := []rune(text)
	var chunks []string
	for len(runes) > limit {
		cut := lastIndex(runes[:limit], '\n')
		if cut <= 0 {
			cut = lastIndex(runes[:limit], ' ')
		}
		if cut <= 0 {
			cut = limit
		}
		chunks = append(chunks, strings.TrimRight(string(runes[:cut]), " \n\t"))
		runes = []rune(strings.TrimLeft(string(runes[cut:]), " \n\t"))
	}
	if len(runes) > 0 || len(chunks) == 0 {
		chunks = append(chunks, string(runes))
	}
	return chunks
}

func lastIndex(runes []rune, r rune) int {
	for i := len(runes) - 1; i >= 0; i-- {
		if runes[i] == r {
			return i
		}
	}
	return -1
}

func truncateRunes(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit])
	}
	return text
}
