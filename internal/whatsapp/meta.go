package whatsapp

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
	"time"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
)

const (
	textTimeout  = 15 * time.Second
	mediaTimeout = 30 * time.Second
	// "Re-engagement message": passou 24h da última mensagem do aluno.
	windowClosedCode = 131047
	GraphURL         = "https://graph.facebook.com"
)

// ErrWindowClosed: texto livre só vale até 24h depois da última mensagem do aluno; depois, só template.
var ErrWindowClosed = errors.New("janela de 24h fechada")

// MetaError é uma resposta fora de 2xx da Graph API (sem o corpo, que pode ter o número).
type MetaError struct{ Status, Code int }

func (e MetaError) Error() string {
	return fmt.Sprintf("meta respondeu %d (código %d)", e.Status, e.Code)
}

// Meta fala com a WhatsApp Cloud API (Graph API oficial).
type Meta struct {
	http     *http.Client
	base     string
	phoneID  string
	token    string
	template string
	language string
}

func NewMeta(httpClient *http.Client, graphURL string, cfg Config) *Meta {
	return &Meta{
		http:     httpClient,
		base:     graphURL + "/" + cfg.GraphVersion,
		phoneID:  cfg.PhoneNumberID,
		token:    cfg.AccessToken,
		template: cfg.NudgeTemplate,
		language: cfg.NudgeLanguage,
	}
}

func (m *Meta) SendText(ctx context.Context, to, text string) error {
	return m.send(ctx, to, "text", map[string]any{"body": text})
}

func (m *Meta) SendImage(ctx context.Context, to string, image agent.Image) error {
	id, err := m.upload(ctx, image.PNGBase64, "symbol.png", "image/png")
	if err != nil {
		return err
	}
	return m.send(ctx, to, "image", map[string]any{"id": id, "caption": image.Caption})
}

func (m *Meta) SendFile(ctx context.Context, to string, file agent.File) error {
	id, err := m.upload(ctx, file.DataBase64, file.Filename, file.Mime)
	if err != nil {
		return err
	}
	return m.send(ctx, to, "document", map[string]any{"id": id, "filename": file.Filename, "caption": file.Caption})
}

func (m *Meta) SendVoice(ctx context.Context, to, oggBase64 string) error {
	id, err := m.upload(ctx, oggBase64, "reply.ogg", "audio/ogg")
	if err != nil {
		return err
	}
	return m.send(ctx, to, "audio", map[string]any{"id": id})
}

// SendNudge manda o template aprovado: o único tipo de mensagem permitido fora da janela de 24h.
func (m *Meta) SendNudge(ctx context.Context, to string) error {
	return m.send(ctx, to, "template", map[string]any{"name": m.template, "language": map[string]string{"code": m.language}})
}

// Download baixa uma mídia recebida: GET /{id} devolve a URL, e o download também exige o token.
func (m *Meta) Download(ctx context.Context, mediaID string) ([]byte, error) {
	var media struct {
		URL string `json:"url"`
	}
	if err := m.call(ctx, http.MethodGet, m.base+"/"+mediaID, "", nil, textTimeout, &media); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, mediaTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, media.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+m.token)
	resp, err := m.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, MetaError{Status: resp.StatusCode}
	}
	return io.ReadAll(resp.Body)
}

func (m *Meta) send(ctx context.Context, to, kind string, content map[string]any) error {
	body, err := json.Marshal(map[string]any{"messaging_product": "whatsapp", "to": to, "type": kind, kind: content})
	if err != nil {
		return err
	}
	return m.call(ctx, http.MethodPost, m.base+"/"+m.phoneID+"/messages", "application/json", body, textTimeout, nil)
}

func (m *Meta) upload(ctx context.Context, dataBase64, filename, mime string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		return "", err
	}

	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	_ = w.WriteField("messaging_product", "whatsapp")
	_ = w.WriteField("type", mime)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filename))
	header.Set("Content-Type", mime)
	part, err := w.CreatePart(header)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}

	var uploaded struct {
		ID string `json:"id"`
	}
	err = m.call(ctx, http.MethodPost, m.base+"/"+m.phoneID+"/media", w.FormDataContentType(), form.Bytes(), mediaTimeout, &uploaded)
	return uploaded.ID, err
}

func (m *Meta) call(ctx context.Context, method, url, contentType string, body []byte, timeout time.Duration, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := m.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		var failure struct {
			Error struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&failure)
		if resp.StatusCode == http.StatusBadRequest && failure.Error.Code == windowClosedCode {
			return ErrWindowClosed
		}
		return MetaError{Status: resp.StatusCode, Code: failure.Error.Code}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
