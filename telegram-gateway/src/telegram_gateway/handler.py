import html
import logging
from typing import Final

from telegram_gateway.agent_client import AgentClient, AgentReply, Progress
from telegram_gateway.telegram.client import TelegramClient
from telegram_gateway.telegram.schemas import TelegramUpdate, classify

logger = logging.getLogger("telegram_gateway.handler")

USER_PREFIX: Final = "tg:"
VOICE_USAGE: Final = "Use /voz on ou /voz off."
VOICE_ON: Final = "🔊 Respostas por voz ligadas."
VOICE_OFF: Final = "🔇 Respostas por voz desligadas."
ERROR_REPLY: Final = "Tive um problema agora 😕 Tente de novo em instantes."


def user_id_of(chat_id: int) -> str:
    """Prefixo 'tg:' isola usuários do Telegram no mesmo Postgres do WhatsApp."""
    return f"{USER_PREFIX}{chat_id}"


def chat_id_of(user_id: str) -> int | None:
    if not user_id.startswith(USER_PREFIX):
        return None
    raw = user_id.removeprefix(USER_PREFIX)
    try:
        return int(raw)
    except ValueError:
        return None


def normalize_command(text: str) -> str:
    """Remove sufixo '@nome_do_bot' em comandos do Telegram (ex.: '/revisar@bot' -> '/revisar')."""
    stripped = text.strip()
    if not stripped.startswith("/"):
        return stripped
    head, sep, tail = stripped.partition(" ")
    command, _, _mention = head.partition("@")
    return f"{command}{sep}{tail}" if sep else command


def format_reply(reply: AgentReply) -> str:
    """Formatação em HTML do Telegram (evita quebras de MarkdownV2 com URLs e sublinhados)."""
    blocks: list[str] = []
    if reply.transcript:
        blocks.append(f"🎧 <i>Entendi:</i> {html.escape(reply.transcript)}")
    if reply.corrections:
        lines = [
            f'• "{html.escape(c.original)}" → "<b>{html.escape(c.corrected)}</b>"\n'
            f"  <i>{html.escape(c.explanation_pt)}</i>"
            for c in reply.corrections
        ]
        blocks.append("✏️ <b>Correções</b>\n" + "\n".join(lines))
    blocks.append(html.escape(reply.text))
    return "\n\n".join(blocks)


def format_progress(progress: Progress) -> str:
    alphabet = (
        f"Alfabeto: {html.escape(progress.alphabet_progress)}\n"
        if progress.alphabet_progress
        else ""
    )
    if progress.mistakes_by_category:
        errors = "\n".join(
            f"• {html.escape(category)}: {count}"
            for category, count in sorted(
                progress.mistakes_by_category.items(), key=lambda kv: -kv[1]
            )
        )
    else:
        errors = "• nenhum erro registrado ainda"
    return (
        f"📈 <b>Seu progresso</b>\n"
        f"Idioma: {html.escape(progress.language_label)}\n"
        f"{alphabet}"
        f"Nível: {html.escape(progress.level)}\n"
        f"Streak: {progress.streak_days} dia(s) 🔥\n\n"
        f"<b>Erros por categoria</b>\n{errors}\n\n"
        f"🎯 Próximo objetivo: {html.escape(progress.next_goal)}"
    )


class WebhookHandler:
    def __init__(self, telegram: TelegramClient, agent: AgentClient) -> None:
        self._telegram = telegram
        self._agent = agent

    async def deliver(self, chat_id: int, reply: AgentReply) -> None:
        # Imagens primeiro: a pergunta do cartão e o fecho da lição vêm depois delas.
        for image in reply.images:
            await self._telegram.send_image(chat_id, image)
        await self._telegram.send_text(chat_id, format_reply(reply))
        for file in reply.files:
            await self._telegram.send_file(chat_id, file)
        if reply.audio_ogg_b64:
            await self._telegram.send_voice(chat_id, reply.audio_ogg_b64)

    async def handle(self, update: TelegramUpdate) -> None:
        """Nunca levanta: roda em background, então um erro aqui só viraria log perdido."""
        if update.message is None:
            return
        chat_id = update.message.chat.id
        try:
            await self._dispatch(chat_id, update)
        except Exception:
            logger.exception("telegram update handling failed")  # sem chat_id nem token no log
            await self._telegram.send_text(chat_id, ERROR_REPLY)

    async def _dispatch(self, chat_id: int, update: TelegramUpdate) -> None:
        assert update.message
        user_id = user_id_of(chat_id)

        match classify(update):
            case "text":
                text = normalize_command(update.message.text or "")
                command_reply = await self._local_command(user_id, text)
                if command_reply is not None:
                    await self._telegram.send_text(chat_id, command_reply)
                    return
                reply = await self._agent.send_text(user_id, text)
            case "audio":
                audio_meta = update.message.audio_file()
                assert audio_meta is not None
                file_id, filename = audio_meta
                audio = await self._telegram.download_file(file_id)
                reply = await self._agent.send_audio(user_id, audio, filename)
            case "unsupported":
                return

        await self.deliver(chat_id, reply)

    async def _local_command(self, user_id: str, text: str) -> str | None:
        """Comandos que não passam pelo grafo (preferência e consulta). None = segue ao agent-api."""
        parts = text.lower().split()
        if not parts:
            return None
        if parts[0] == "/progresso":
            return format_progress(await self._agent.get_progress(user_id))
        if parts[0] == "/voz":
            if parts[1:] not in (["on"], ["off"]):
                return VOICE_USAGE
            enabled = parts[1] == "on"
            await self._agent.set_voice_replies(user_id, enabled)
            return VOICE_ON if enabled else VOICE_OFF
        return None
