from functools import lru_cache
from typing import Annotated

from pydantic import SecretStr, field_validator
from pydantic_settings import BaseSettings, NoDecode, SettingsConfigDict

from whatsapp_gateway.meta.schemas import canonical_number


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_file=".env", extra="ignore")

    # WhatsApp Cloud API (Meta for Developers > seu app > WhatsApp > API Setup)
    meta_access_token: SecretStr
    meta_phone_number_id: str
    meta_app_secret: SecretStr  # valida a assinatura X-Hub-Signature-256 do webhook
    meta_verify_token: SecretStr  # você inventa; o mesmo valor vai no painel do webhook
    meta_graph_version: str = "v23.0"
    # Template aprovado usado fora da janela de 24h (missão/lembrete). Crie no WhatsApp Manager.
    meta_nudge_template: str = "estudo_lembrete"
    meta_nudge_language: str = "pt_BR"

    # Números (wa_id: só dígitos) separados por vírgula: "5511999999999,..."
    allowed_numbers: Annotated[list[str], NoDecode]

    agent_api_url: str
    internal_api_key: SecretStr  # compartilhada com o agent-api

    @field_validator("allowed_numbers", mode="before")
    @classmethod
    def _split_csv(cls, value: object) -> object:
        if isinstance(value, str):
            return [canonical_number(item.strip()) for item in value.split(",") if item.strip()]

        return value


@lru_cache
def get_settings() -> Settings:
    return Settings()
