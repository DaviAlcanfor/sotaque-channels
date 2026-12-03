package telegram

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strings"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
)

const (
	voiceUsage = "Use /voz on ou /voz off."
	voiceOn    = "🔊 Respostas por voz ligadas."
	voiceOff   = "🔇 Respostas por voz desligadas."
	errorReply = "Tive um problema agora 😕 Tente de novo em instantes."
)

// FormatReply usa o HTML do Telegram (o MarkdownV2 quebra com URLs e sublinhados).
func FormatReply(reply agent.Reply) string {
	var blocks []string
	if reply.Transcript != "" {
		blocks = append(blocks, "🎧 <i>Entendi:</i> "+html.EscapeString(reply.Transcript))
	}
	if len(reply.Corrections) > 0 {
		lines := make([]string, len(reply.Corrections))
		for i, c := range reply.Corrections {
			lines[i] = fmt.Sprintf("• \"%s\" → \"<b>%s</b>\"\n  <i>%s</i>",
				html.EscapeString(c.Original), html.EscapeString(c.Corrected), html.EscapeString(c.ExplanationPT))
		}
		blocks = append(blocks, "✏️ <b>Correções</b>\n"+strings.Join(lines, "\n"))
	}
	blocks = append(blocks, html.EscapeString(reply.Text))
	return strings.Join(blocks, "\n\n")
}

func FormatProgress(p agent.Progress) string {
	alphabet := ""
	if p.AlphabetProgress != "" {
		alphabet = "Alfabeto: " + html.EscapeString(p.AlphabetProgress) + "\n"
	}

	errorsBlock := "• nenhum erro registrado ainda"
	if categories := p.MistakeCategories(); len(categories) > 0 {
		lines := make([]string, len(categories))
		for i, c := range categories {
			lines[i] = fmt.Sprintf("• %s: %d", html.EscapeString(c), p.MistakesByCategory[c])
		}
		errorsBlock = strings.Join(lines, "\n")
	}

	return fmt.Sprintf(
		"📈 <b>Seu progresso</b>\nIdioma: %s\n%sNível: %s\nStreak: %d dia(s) 🔥\n\n<b>Erros por categoria</b>\n%s\n\n🎯 Próximo objetivo: %s",
		html.EscapeString(p.LanguageLabel), alphabet, html.EscapeString(p.Level), p.StreakDays, errorsBlock, html.EscapeString(p.NextGoal),
	)
}

// Handler responde ao aluno: chama o agents e entrega pelo bot.
type Handler struct {
	bot   *Bot
	agent *agent.Client
	log   *slog.Logger
}

func NewHandler(bot *Bot, agentClient *agent.Client, log *slog.Logger) *Handler {
	return &Handler{bot: bot, agent: agentClient, log: log}
}

// Deliver manda as imagens primeiro: a pergunta do cartão e o fecho da lição vêm depois delas.
func (h *Handler) Deliver(ctx context.Context, chatID int64, reply agent.Reply) error {
	for _, image := range reply.Images {
		if err := h.bot.SendImage(ctx, chatID, image); err != nil {
			return err
		}
	}
	if err := h.bot.SendText(ctx, chatID, FormatReply(reply)); err != nil {
		return err
	}
	for _, file := range reply.Files {
		if err := h.bot.SendFile(ctx, chatID, file); err != nil {
			return err
		}
	}
	if reply.AudioOGGB64 != "" {
		return h.bot.SendVoice(ctx, chatID, reply.AudioOGGB64)
	}
	return nil
}

// Handle nunca falha para fora: roda em segundo plano, então um erro só vira log (sem chat_id nem token).
func (h *Handler) Handle(ctx context.Context, u Update) {
	if u.Message == nil {
		return
	}
	chatID := u.Message.Chat.ID
	defer func() {
		if r := recover(); r != nil {
			h.log.Error("telegram: pânico ao responder", "panic", fmt.Sprint(r))
		}
	}()

	if err := h.dispatch(ctx, chatID, u); err != nil {
		h.log.Error("telegram: falha ao responder", "error", err.Error())
		if err := h.bot.SendText(ctx, chatID, errorReply); err != nil {
			h.log.Error("telegram: falha ao avisar o aluno", "error", err.Error())
		}
	}
}

func (h *Handler) dispatch(ctx context.Context, chatID int64, u Update) error {
	userID := UserIDOf(chatID)

	var reply agent.Reply
	var err error
	switch Classify(u) {
	case Text:
		text := NormalizeCommand(u.Message.Text)
		if answer, ok, err := h.localCommand(ctx, userID, text); ok || err != nil {
			if err != nil {
				return err
			}
			return h.bot.SendText(ctx, chatID, answer)
		}
		reply, err = h.agent.SendText(ctx, userID, text)
	case Audio:
		fileID, filename, _ := u.Message.AudioFile()
		audio, downloadErr := h.bot.Download(ctx, fileID)
		if downloadErr != nil {
			return downloadErr
		}
		reply, err = h.agent.SendAudio(ctx, userID, audio, filename)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	return h.Deliver(ctx, chatID, reply)
}

// localCommand trata o que não passa pelo tutor (preferência e consulta).
func (h *Handler) localCommand(ctx context.Context, userID, text string) (string, bool, error) {
	parts := strings.Fields(strings.ToLower(text))
	if len(parts) == 0 {
		return "", false, nil
	}

	switch parts[0] {
	case "/progresso":
		progress, err := h.agent.Progress(ctx, userID)
		if err != nil {
			return "", true, err
		}
		return FormatProgress(progress), true, nil
	case "/voz":
		if len(parts) != 2 || (parts[1] != "on" && parts[1] != "off") {
			return voiceUsage, true, nil
		}
		enabled := parts[1] == "on"
		if err := h.agent.SetVoiceReplies(ctx, userID, enabled); err != nil {
			return "", true, err
		}
		if enabled {
			return voiceOn, true, nil
		}
		return voiceOff, true, nil
	}
	return "", false, nil
}
