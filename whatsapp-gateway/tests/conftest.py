import json
import os
from pathlib import Path
from typing import Any

os.environ.setdefault("GREEN_API_URL", "https://green.test")
os.environ.setdefault("GREEN_API_MEDIA_URL", "https://media.green.test")
os.environ.setdefault("GREEN_API_INSTANCE_ID", "1101")
os.environ.setdefault("GREEN_API_TOKEN", "green-token")
os.environ.setdefault("GREEN_WEBHOOK_TOKEN", "hook-token")
os.environ.setdefault("ALLOWED_CHAT_IDS", "5511999999999@c.us")
os.environ.setdefault("AGENT_API_URL", "https://agent.test")
os.environ.setdefault("INTERNAL_API_KEY", "internal-test")

FIXTURES = Path(__file__).parent / "fixtures"


def load_fixture(name: str) -> dict[str, Any]:
    data: dict[str, Any] = json.loads((FIXTURES / name).read_text(encoding="utf-8"))
    return data
