import json
import os
from pathlib import Path
from typing import Any

os.environ.setdefault("TELEGRAM_BOT_TOKEN", "123456:tg-bot-token")
os.environ.setdefault("TELEGRAM_WEBHOOK_SECRET", "tg-hook-secret")
os.environ.setdefault("TELEGRAM_API_URL", "https://telegram.test")
os.environ.setdefault("ALLOWED_CHAT_IDS", "123456789")
os.environ.setdefault("AGENT_API_URL", "https://agent.test")
os.environ.setdefault("INTERNAL_API_KEY", "internal-test")

FIXTURES = Path(__file__).parent / "fixtures"


def load_fixture(name: str) -> dict[str, Any]:
    data: dict[str, Any] = json.loads((FIXTURES / name).read_text(encoding="utf-8"))
    return data
