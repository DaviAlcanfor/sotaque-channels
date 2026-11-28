from functools import lru_cache
from typing import Annotated, Final

from pydantic import SecretStr, field_validator
from pydantic_settings import BaseSettings, NoDecode, SettingsConfigDict

TELEGRAM_API_DEFAULT_URL: Final = "https://api.telegram.org"


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_file=".env", extra="ignore")

    telegram_bot_token: SecretStr
    # Opcional em polling local; obrigatório para autenticar POST /webhooks/telegram.
    telegram_webhook_secret: SecretStr = SecretStr("")
    telegram_api_url: str = TELEGRAM_API_DEFAULT_URL

    # chat_ids inteiros separados por vírgula: "123456789,987654321"
    allowed_chat_ids: Annotated[list[int], NoDecode]

    agent_api_url: str
    internal_api_key: SecretStr  # compartilhada com o agent-api

    @field_validator("allowed_chat_ids", mode="before")
    @classmethod
    def _split_csv(cls, value: object) -> object:
        if isinstance(value, int):
            return [value]
        if isinstance(value, str):
            return [int(item.strip()) for item in value.split(",") if item.strip()]
        return value


@lru_cache
def get_settings() -> Settings:
    return Settings()
