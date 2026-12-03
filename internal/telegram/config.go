package telegram

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
)

// Config vem só de variáveis de ambiente (os mesmos nomes do gateway em Python).
type Config struct {
	BotToken string // TELEGRAM_BOT_TOKEN
	// Obrigatório no webhook (autentica POST /webhooks/telegram); dispensável no polling local.
	WebhookSecret string // TELEGRAM_WEBHOOK_SECRET
	APIURL        string // TELEGRAM_API_URL
	// Allowlist: chat_ids separados por vírgula.
	AllowedChats   map[int64]bool // ALLOWED_CHAT_IDS
	AgentAPIURL    string         // AGENT_API_URL
	InternalAPIKey string         // INTERNAL_API_KEY: compartilhada com o agents
}

func LoadConfig(getenv func(string) string) (Config, error) {
	cfg := Config{
		BotToken:       getenv("TELEGRAM_BOT_TOKEN"),
		WebhookSecret:  getenv("TELEGRAM_WEBHOOK_SECRET"),
		APIURL:         cmp.Or(getenv("TELEGRAM_API_URL"), APIURL),
		AllowedChats:   map[int64]bool{},
		AgentAPIURL:    strings.TrimRight(getenv("AGENT_API_URL"), "/"),
		InternalAPIKey: getenv("INTERNAL_API_KEY"),
	}
	for _, raw := range strings.Split(getenv("ALLOWED_CHAT_IDS"), ",") {
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("ALLOWED_CHAT_IDS: %q não é um chat_id", raw)
		}
		cfg.AllowedChats[id] = true
	}

	required := map[string]string{
		"TELEGRAM_BOT_TOKEN": cfg.BotToken, "AGENT_API_URL": cfg.AgentAPIURL, "INTERNAL_API_KEY": cfg.InternalAPIKey,
	}
	for name, value := range required {
		if value == "" {
			return Config{}, fmt.Errorf("variável de ambiente obrigatória: %s", name)
		}
	}
	return cfg, nil
}
