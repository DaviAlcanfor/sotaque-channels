import logging
from typing import Final

from whatsapp_gateway.agent_client import AgentClient, AgentReply, Progress
from whatsapp_gateway.greenapi.client import GreenApiClient
from whatsapp_gateway.greenapi.schemas import GreenWebhook, classify

logger = logging.getLogger("whatsapp_gateway.handler")

CHAT_SUFFIX: Final = "@c.us"
VOICE_USAGE: Final = "Use /voz on ou /voz off."
VOICE_ON: Final = "🔊 Respostas por voz ligadas."
VOICE_OFF: Final = "🔇 Respostas por voz desligadas."
ERROR_REPLY: Final = "Tive um problema agora 😕 Tente de novo em instantes."


def user_id_of(chat_id: str) -> str:
    return chat_id.removesuffix(CHAT_SUFFIX)


def chat_id_of(user_id: str) -> str:
    return f"{user_id}{CHAT_SUFFIX}"


def format_reply(reply: AgentReply) -> str:
    """Formatação específica do WhatsApp (negrito/itálico)."""
    blocks: list[str] = []
    if reply.transcript:
        blocks.append(f"🎧 _Entendi:_ {reply.transcript}")
    if reply.corrections:
        lines = [
            f'• "{c.original}" → "*{c.corrected}*"\n  _{c.explanation_pt}_'
            for c in reply.corrections
        ]
        blocks.append("✏️ *Correções*\n" + "\n".join(lines))
    blocks.append(reply.text)
    return "\n\n".join(blocks)


def format_progress(progress: Progress) -> str:
    alphabet = f"Alfabeto: {progress.alphabet_progress}\n" if progress.alphabet_progress else ""
    if progress.mistakes_by_category:
        errors = "\n".join(
            f"• {category}: {count}"
            for category, count in sorted(
                progress.mistakes_by_category.items(), key=lambda kv: -kv[1]
            )
        )
    else:
        errors = "• nenhum erro registrado ainda"
    return (
        f"📈 *Seu progresso*\n"
        f"Idioma: {progress.language_label}\n"
        f"{alphabet}"
        f"Nível: {progress.level}\n"
        f"Streak: {progress.streak_days} dia(s) 🔥\n\n"
        f"*Erros por categoria*\n{errors}\n\n"
        f"🎯 Próximo objetivo: {progress.next_goal}"
    )


class WebhookHandler:
    def __init__(self, green: GreenApiClient, agent: AgentClient) -> None:
        self._green = green
        self._agent = agent

    async def deliver(self, chat_id: str, reply: AgentReply) -> None:
        # Imagens primeiro: a pergunta do cartão e o fecho da lição vêm depois delas.
        for image in reply.images:
            await self._green.send_image(chat_id, image.png_b64, image.caption)
        await self._green.send_text(chat_id, format_reply(reply))
        for file in reply.files:
            await self._green.send_file(
                chat_id, file.filename, file.mime, file.data_b64, file.caption
            )
        if reply.audio_ogg_b64:
            await self._green.send_voice(chat_id, reply.audio_ogg_b64)

    async def handle(self, webhook: GreenWebhook) -> None:
        """Nunca levanta: roda em background, então um erro aqui só viraria log perdido."""
        if not (webhook.sender_data and webhook.message_data):
            return
        chat_id = webhook.sender_data.chat_id
        try:
            await self._dispatch(chat_id, webhook)
        except Exception:
            logger.exception("webhook handling failed")  # sem chat_id no log
            await self._green.send_text(chat_id, ERROR_REPLY)

    async def _dispatch(self, chat_id: str, webhook: GreenWebhook) -> None:
        assert webhook.message_data
        user_id = user_id_of(chat_id)

        match classify(webhook):
            case "text":
                text = (webhook.message_data.text() or "").strip()
                command_reply = await self._local_command(user_id, text)
                if command_reply is not None:
                    await self._green.send_text(chat_id, command_reply)
                    return
                reply = await self._agent.send_text(user_id, text)
            case "audio":
                assert webhook.message_data.file_message_data
                url = webhook.message_data.file_message_data.download_url
                reply = await self._agent.send_audio(user_id, await self._green.download(url))
            case "unsupported":
                return

        await self.deliver(chat_id, reply)

    async def _local_command(self, user_id: str, text: str) -> str | None:
        """Comandos que não passam pelo grafo (preferência e consulta). None = não é comando local."""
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
