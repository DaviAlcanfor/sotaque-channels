// Package agent é o cliente do sotaque-agents (contrato /v1). Mudou lá, muda aqui no mesmo PR.
package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"slices"
	"time"
)

// Timeout de uma rodada: LLM, transcrição e voz na mesma chamada.
const Timeout = 90 * time.Second

type Correction struct {
	Original      string `json:"original"`
	Corrected     string `json:"corrected"`
	ExplanationPT string `json:"explanation_pt"`
}

type Image struct {
	PNGBase64 string `json:"png_b64"`
	Caption   string `json:"caption"`
}

type File struct {
	Filename   string `json:"filename"`
	Mime       string `json:"mime"`
	DataBase64 string `json:"data_b64"`
	Caption    string `json:"caption"`
}

// Reply é a resposta de uma rodada do tutor.
type Reply struct {
	Text        string       `json:"text"`
	Corrections []Correction `json:"corrections"`
	Transcript  string       `json:"transcript"`    // preenchido quando a entrada foi áudio
	AudioOGGB64 string       `json:"audio_ogg_b64"` // nota de voz, se o aluno ligou /voz
	Images      []Image      `json:"images"`
	Files       []File       `json:"files"`
}

type Progress struct {
	AlphabetProgress   string         `json:"alphabet_progress"`
	LanguageLabel      string         `json:"language_label"`
	Level              string         `json:"level"`
	StreakDays         int            `json:"streak_days"`
	MistakesByCategory map[string]int `json:"mistakes_by_category"`
	NextGoal           string         `json:"next_goal"`
}

// MistakeCategories devolve as categorias de erro da mais frequente para a menos; empate pelo
// nome, para a ordem não variar entre execuções.
func (p Progress) MistakeCategories() []string {
	return slices.SortedFunc(maps.Keys(p.MistakesByCategory), func(a, b string) int {
		return cmp.Or(cmp.Compare(p.MistakesByCategory[b], p.MistakesByCategory[a]), cmp.Compare(a, b))
	})
}

// StatusError é uma resposta fora de 2xx do agents.
type StatusError struct{ Code int }

func (e StatusError) Error() string { return fmt.Sprintf("agents respondeu %d", e.Code) }

type Client struct {
	http *http.Client
	base string
	key  string
}

func New(httpClient *http.Client, baseURL, internalKey string) *Client {
	return &Client{http: httpClient, base: baseURL + "/v1", key: internalKey}
}

func (c *Client) SendText(ctx context.Context, userID, text string) (Reply, error) {
	body, _ := json.Marshal(map[string]string{"text": text})
	var reply Reply
	err := c.do(ctx, http.MethodPost, "/conversations/"+userID+"/messages", "application/json", body, &reply)
	return reply, err
}

// SendAudio manda o áudio do aluno; o nome do arquivo diz o formato (`.ogg`, `.mp3`) para a transcrição.
func (c *Client) SendAudio(ctx context.Context, userID string, audio []byte, filename string) (Reply, error) {
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		return Reply{}, err
	}
	if _, err := part.Write(audio); err != nil {
		return Reply{}, err
	}
	if err := w.Close(); err != nil {
		return Reply{}, err
	}

	var reply Reply
	err = c.do(ctx, http.MethodPost, "/conversations/"+userID+"/audio", w.FormDataContentType(), form.Bytes(), &reply)
	return reply, err
}

func (c *Client) SetVoiceReplies(ctx context.Context, userID string, enabled bool) error {
	body, _ := json.Marshal(map[string]bool{"voice_replies": enabled})
	return c.do(ctx, http.MethodPatch, "/learners/"+userID+"/preferences", "application/json", body, nil)
}

func (c *Client) Progress(ctx context.Context, userID string) (Progress, error) {
	var progress Progress
	err := c.do(ctx, http.MethodGet, "/learners/"+userID+"/progress", "", nil, &progress)
	return progress, err
}

func (c *Client) do(ctx context.Context, method, path, contentType string, body []byte, out any) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("X-Internal-Key", c.key)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		_, _ = io.Copy(io.Discard, resp.Body)
		return StatusError{Code: resp.StatusCode}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
