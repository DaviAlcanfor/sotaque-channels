from collections import OrderedDict
from typing import Final

MAX_REMEMBERED: Final = 1000


class Deduplicator:
    """Idempotência por update_id do Telegram.

    ponytail: memória do processo; um restart pode reprocessar um webhook reenviado.
    Se incomodar, mover para o Postgres.
    """

    def __init__(self) -> None:
        self._seen: OrderedDict[int, None] = OrderedDict()

    async def first_time(self, update_id: int) -> bool:
        if update_id in self._seen:
            return False
        self._seen[update_id] = None
        if len(self._seen) > MAX_REMEMBERED:
            self._seen.popitem(last=False)
        return True
