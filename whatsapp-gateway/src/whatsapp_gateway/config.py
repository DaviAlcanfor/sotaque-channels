from functools import lru_cache
from typing import Annotated

from pydantic import SecretStr, field_validator
from pydantic_settings import BaseSettings, NoDecode, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_file=".env", extra="ignore")

    # URLs por instância: copie do console da Green API (ex.: https://7103.api.greenapi.com).
    green_api_url: str
    green_api_media_url: str
    green_api_instance_id: str
    green_api_token: SecretStr
    green_webhook_token: SecretStr

    # chatIds separados por vírgula: "5511999999999@c.us,..."
    allowed_chat_ids: Annotated[list[str], NoDecode]

    agent_api_url: str
    internal_api_key: SecretStr  # compartilhada com o agent-api

    @field_validator("allowed_chat_ids", mode="before")
    @classmethod
    def _split_csv(cls, value: object) -> object:
        if isinstance(value, str):
            return [item.strip() for item in value.split(",") if item.strip()]
        return value


@lru_cache
def get_settings() -> Settings:
    return Settings()
