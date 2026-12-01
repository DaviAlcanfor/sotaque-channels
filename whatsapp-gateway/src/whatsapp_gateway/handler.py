import logging
from typing import Final

from whatsapp_gateway.agent_client import AgentClient, AgentReply, Progress
from whatsapp_gateway.meta.client import MetaClient, WindowClosedError
from whatsapp_gateway.meta.schemas import InboundMessage, canonical_number, classify

logger = logging.getLogger("whatsapp_gateway.handler")

VOICE_USAGE: Final = "Use /voz on ou /voz off."
VOICE_ON: Final = "🔊 Respostas por voz ligadas."
VOICE_OFF: Final = "🔇 Respostas por voz desligadas."
ERROR_REPLY: Final = "Tive um problema agora 😕 Tente de novo em instantes."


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
    def __init__(self, meta: MetaClient, agent: AgentClient) -> None:
        self._meta = meta
        self._agent = agent

    async def deliver(self, to: str, reply: AgentReply) -> None:
        # Imagens primeiro: a pergunta do cartão e o fecho da lição vêm depois delas.
        for image in reply.images:
            await self._meta.send_image(to, image)
        await self._meta.send_text(to, format_reply(reply))
        for file in reply.files:
            await self._meta.send_file(to, file)
        if reply.audio_ogg_b64:
            await self._meta.send_voice(to, reply.audio_ogg_b64)

    async def deliver_proactive(self, to: str, reply: AgentReply) -> None:
        """Mensagem que o aluno não pediu (missão, lembrete). Passadas 24h do último contato a
        Meta recusa texto livre: manda o template e o conteúdo é descartado.

        ponytail: sem fila. Se quiser entregar o conteúdo quando o aluno responder, guardar
        um `outbox` no agent-api e entregá-lo na próxima mensagem recebida.
        """
        try:
            await self.deliver(to, reply)
        except WindowClosedError:
            await self._meta.send_nudge(to)

    async def handle(self, message: InboundMessage) -> None:
        """Nunca levanta: roda em background, então um erro aqui só viraria log perdido."""
        to = message.sender
        try:
            await self._dispatch(to, message)
        except Exception:
            logger.exception("webhook handling failed")  # sem o número no log
            await self._meta.send_text(to, ERROR_REPLY)

    async def _dispatch(self, to: str, message: InboundMessage) -> None:
        user_id = canonical_number(to)

        match classify(message):
            case "text":
                assert message.text
                text = message.text.body.strip()
                command_reply = await self._local_command(user_id, text)
                if command_reply is not None:
                    await self._meta.send_text(to, command_reply)

                    return

                reply = await self._agent.send_text(user_id, text)
            case "audio":
                assert message.audio
                audio = await self._meta.download(message.audio.id)
                reply = await self._agent.send_audio(user_id, audio)
            case "unsupported":
                return

        await self.deliver(to, reply)

    async def _local_command(self, user_id: str, text: str) -> str | None:
        """Comandos que não passam pelo tutor (preferência e consulta). None = não é comando local."""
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
