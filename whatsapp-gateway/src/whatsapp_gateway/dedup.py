from collections import OrderedDict
from typing import Final

MAX_REMEMBERED: Final = 1000


class Deduplicator:
    """Idempotência por idMessage.

    ponytail: memória do processo; um restart pode reprocessar um webhook reenviado.
    Se incomodar, mover para uma tabela `processed_messages` no Postgres.
    """

    def __init__(self) -> None:
        self._seen: OrderedDict[str, None] = OrderedDict()

    async def first_time(self, message_id: str) -> bool:
        if message_id in self._seen:
            return False

        self._seen[message_id] = None
        if len(self._seen) > MAX_REMEMBERED:
            self._seen.popitem(last=False)

        return True
