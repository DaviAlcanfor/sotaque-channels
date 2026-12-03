// Package telegram é o gateway da Bot API oficial do Telegram (webhook em produção, polling local).
package telegram

import (
	"strconv"
	"strings"
)

// O prefixo isola os alunos do Telegram dos do WhatsApp no banco do agents.
const userPrefix = "tg:"

type Update struct {
	UpdateID int64    `json:"update_id"`
	Message  *Message `json:"message"`
}

type Message struct {
	MessageID int64 `json:"message_id"`
	Chat      struct {
		ID int64 `json:"id"`
	} `json:"chat"`
	Text  string `json:"text"`
	Voice *struct {
		FileID string `json:"file_id"`
	} `json:"voice"`
	Audio *struct {
		FileID   string `json:"file_id"`
		FileName string `json:"file_name"`
	} `json:"audio"`
}

// AudioFile devolve o arquivo de áudio da mensagem: nota de voz (.ogg) ou arquivo de áudio.
func (m *Message) AudioFile() (fileID, filename string, ok bool) {
	switch {
	case m.Voice != nil:
		return m.Voice.FileID, "audio.ogg", true
	case m.Audio != nil:
		if m.Audio.FileName != "" {
			return m.Audio.FileID, m.Audio.FileName, true
		}
		return m.Audio.FileID, "audio.mp3", true
	}
	return "", "", false
}

type Kind int

const (
	Unsupported Kind = iota
	Text
	Audio
)

func Classify(u Update) Kind {
	if u.Message == nil {
		return Unsupported
	}
	if _, _, ok := u.Message.AudioFile(); ok {
		return Audio
	}
	if strings.TrimSpace(u.Message.Text) != "" {
		return Text
	}
	return Unsupported
}

func UserIDOf(chatID int64) string { return userPrefix + strconv.FormatInt(chatID, 10) }

// ChatIDOf é o inverso de UserIDOf; ok é falso para ids que não são do Telegram.
func ChatIDOf(userID string) (int64, bool) {
	raw, found := strings.CutPrefix(userID, userPrefix)
	if !found {
		return 0, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil
}

// NormalizeCommand tira o "@nome_do_bot" dos comandos ("/revisar@bot" → "/revisar").
func NormalizeCommand(text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return text
	}
	head, tail, hasArgs := strings.Cut(text, " ")
	command, _, _ := strings.Cut(head, "@")
	if hasArgs {
		return command + " " + tail
	}
	return command
}
