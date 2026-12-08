import shutil
import uuid
from collections.abc import Iterator
from pathlib import Path

import pytest

from fast_sub.cli.runtime import _should_load_dotenv, _should_use_command_app
from fast_sub.config import AppConfig, load_dotenv


@pytest.fixture
def work_dir() -> Iterator[Path]:
    path = (Path(".test-work") / uuid.uuid4().hex).resolve()
    path.mkdir(parents=True)
    try:
        yield path
    finally:
        shutil.rmtree(path)


def test_cli_dispatches_known_commands_to_command_app() -> None:
    assert _should_use_command_app(["doctor"])
    assert _should_use_command_app(["probe", "video.mp4"])
    assert _should_use_command_app(["run", "video.mp4"])


def test_cli_keeps_bare_input_compatible_with_legacy_run() -> None:
    assert not _should_use_command_app(["video.mp4"])
    assert not _should_use_command_app(["C:/media/video.mp4"])


def test_load_dotenv_sets_missing_values_without_overriding(
    monkeypatch: pytest.MonkeyPatch,
    work_dir: Path,
) -> None:
    dotenv = work_dir / ".env"
    dotenv.write_text(
        "OPENAI_API_KEY=sk-from-dotenv\n"
        'OPENAI_BASE_URL="https://example.test/v1"\n'
        "EXISTING=from-file\n"
        "COMMENTED=value # ignored comment\n",
        encoding="utf-8",
    )
    monkeypatch.delenv("OPENAI_API_KEY", raising=False)
    monkeypatch.delenv("OPENAI_BASE_URL", raising=False)
    monkeypatch.setenv("EXISTING", "from-env")

    loaded = load_dotenv(dotenv)

    assert loaded["OPENAI_API_KEY"] == "sk-from-dotenv"
    assert loaded["OPENAI_BASE_URL"] == "https://example.test/v1"
    assert "EXISTING" not in loaded
    assert loaded["COMMENTED"] == "value"
    assert __import__("os").environ["EXISTING"] == "from-env"


def test_app_config_reads_dynamic_env_defaults(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("OPENAI_API_KEY", "sk-first")
    monkeypatch.setenv("OPENAI_BASE_URL", "https://first.example/v1")
    first = AppConfig()

    monkeypatch.setenv("OPENAI_API_KEY", "sk-second")
    monkeypatch.setenv("OPENAI_BASE_URL", "https://second.example/v1")
    second = AppConfig()

    assert first.stt.api_key == "sk-first"
    assert first.stt.base_url == "https://first.example/v1"
    assert second.stt.api_key == "sk-second"
    assert second.translator.base_url == "https://second.example/v1"


def test_should_load_dotenv_respects_isolation_flags(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.delenv("FAST_SUB_NO_DOTENV", raising=False)
    monkeypatch.delenv("FAST_SUB_PACKAGED_RUNTIME_ONLY", raising=False)
    assert _should_load_dotenv() is True

    monkeypatch.setenv("FAST_SUB_NO_DOTENV", "1")
    assert _should_load_dotenv() is False

    monkeypatch.delenv("FAST_SUB_NO_DOTENV", raising=False)
    monkeypatch.setenv("FAST_SUB_PACKAGED_RUNTIME_ONLY", "1")
    assert _should_load_dotenv() is False
