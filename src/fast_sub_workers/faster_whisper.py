from __future__ import annotations

import argparse
import importlib
import json
import sys
import time
from pathlib import Path
from typing import Any

from pydantic import ValidationError

from fast_sub.contracts.provider import ProviderWord, SttProviderSegment
from fast_sub.contracts.worker import SttWorkerRequest, SttWorkerResponse, WorkerErrorResponse

PROVIDER_ID = "local-faster-whisper"
SUPPORTED_DEVICES = {"auto", "cuda", "cpu"}
SUPPORTED_COMPUTE_TYPES = {"auto", "float16", "int8_float16", "int8"}
SUPPORTED_VAD = {"off", "normal", "aggressive"}
SUPPORTED_MODES = {"fast", "balanced", "quality"}


class WorkerFailure(RuntimeError):
    def __init__(
        self,
        code: str,
        message: str,
        *,
        retryable: bool = False,
        details: dict[str, Any] | None = None,
    ) -> None:
        super().__init__(message)
        self.code = code
        self.retryable = retryable
        self.details = details or {}


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="fast-sub-worker-faster-whisper")
    parser.add_argument("--request", required=True)
    parser.add_argument("--response", required=True)
    args = parser.parse_args(argv)

    response_path = Path(args.response)
    try:
        request = _read_request(Path(args.request))
        response = transcribe(request)
        _write_json(response_path, response.model_dump(mode="json"))
        return 0
    except WorkerFailure as exc:
        _log_error(exc.code, str(exc))
        _write_error_response(
            response_path,
            code=exc.code,
            message=str(exc),
            retryable=exc.retryable,
            details=exc.details,
        )
        return 1
    except Exception as exc:  # pragma: no cover - final safety net for worker process isolation
        _log_error("TRANSCRIBE_FAILED", str(exc))
        _write_error_response(
            response_path,
            code="TRANSCRIBE_FAILED",
            message=str(exc),
            retryable=False,
            details={"exception": exc.__class__.__name__},
        )
        return 1


def transcribe(request: SttWorkerRequest) -> SttWorkerResponse:
    _validate_request_options(request)
    if not request.model_path.exists():
        raise WorkerFailure(
            "MODEL_NOT_FOUND",
            "Model path does not exist.",
            details={"model_path": str(request.model_path)},
        )
    if not request.model_path.is_dir():
        raise WorkerFailure(
            "MODEL_NOT_FOUND",
            "Model path must be a faster-whisper model directory.",
            details={"model_path": str(request.model_path)},
        )
    if not request.audio_path.exists():
        raise WorkerFailure(
            "INVALID_REQUEST",
            "Audio path does not exist.",
            details={"audio_path": str(request.audio_path)},
        )

    faster_whisper = _import_faster_whisper()
    device = _resolve_device(request.device)
    compute_type = _resolve_compute_type(request.compute_type, device)
    transcribe_kwargs, warnings = _build_transcribe_kwargs(request)

    start = time.perf_counter()
    try:
        try:
            model = faster_whisper.WhisperModel(
                str(request.model_path),
                device=device,
                compute_type=compute_type,
            )
        except Exception as exc:
            if request.device == "auto" and device == "cuda":
                fallback_compute = _resolve_compute_type(request.compute_type, "cpu")
                warnings.append(
                    f"CUDA initialization failed ({exc}); fell back to CPU ({fallback_compute})."
                )
                device = "cpu"
                compute_type = fallback_compute
                model = faster_whisper.WhisperModel(
                    str(request.model_path),
                    device=device,
                    compute_type=compute_type,
                )
            else:
                raise
        transcriber = model
        if request.batch_size > 1:
            pipeline_cls = getattr(faster_whisper, "BatchedInferencePipeline", None)
            if pipeline_cls is None:
                warnings.append(
                    "batch_size was ignored because BatchedInferencePipeline is unavailable."
                )
            else:
                transcriber = pipeline_cls(model=model)
                transcribe_kwargs["batch_size"] = request.batch_size

        segments, info = _transcribe_once_with_clip_timestamp_fallback(
            transcriber, request.audio_path, transcribe_kwargs, warnings
        )
        if not segments and transcribe_kwargs.get("vad_filter") is True:
            fallback_kwargs = dict(transcribe_kwargs)
            fallback_kwargs["vad_filter"] = False
            fallback_kwargs.pop("vad_parameters", None)
            fallback_kwargs.pop("batch_size", None)
            warnings.append("No segments returned with VAD; retried with VAD disabled.")
            segments, info = _transcribe_once_with_clip_timestamp_fallback(
                model, request.audio_path, fallback_kwargs, warnings
            )
        provider_segments = [
            converted
            for segment in segments
            if (converted := _convert_segment(segment)) is not None
        ]
    except WorkerFailure:
        raise
    except Exception as exc:
        raise WorkerFailure(
            "TRANSCRIBE_FAILED",
            f"faster-whisper transcription failed: {exc}",
            details={"exception": exc.__class__.__name__},
        ) from exc

    elapsed_sec = time.perf_counter() - start
    if not provider_segments:
        raise WorkerFailure("EMPTY_SEGMENTS", "faster-whisper returned no segments.")

    language = getattr(info, "language", None) or (
        request.language if request.language != "auto" else "unknown"
    )
    return SttWorkerResponse(
        provider=PROVIDER_ID,
        language=language,
        elapsed_sec=elapsed_sec,
        actual_device=device,
        actual_compute_type=compute_type,
        segments=provider_segments,
        warnings=warnings,
    )


def _transcribe_once(
    transcriber: Any,
    audio_path: Path,
    kwargs: dict[str, Any],
) -> tuple[list[Any], Any]:
    segments_iter, info = transcriber.transcribe(str(audio_path), **kwargs)
    return list(segments_iter), info


def _transcribe_once_with_clip_timestamp_fallback(
    transcriber: Any,
    audio_path: Path,
    kwargs: dict[str, Any],
    warnings: list[str],
) -> tuple[list[Any], Any]:
    try:
        return _transcribe_once(transcriber, audio_path, kwargs)
    except RuntimeError as exc:
        if kwargs.get("vad_filter") is False and _is_clip_timestamps_error(exc):
            fallback_kwargs = dict(kwargs)
            fallback_kwargs["vad_filter"] = True
            warnings.append(
                "faster-whisper required clip timestamps with VAD disabled; "
                "retried with VAD enabled."
            )
            return _transcribe_once(transcriber, audio_path, fallback_kwargs)
        raise


def _is_clip_timestamps_error(exc: RuntimeError) -> bool:
    message = str(exc).lower()
    return "no clip timestamps found" in message and "vad_filter" in message


def _read_request(request_path: Path) -> SttWorkerRequest:
    try:
        payload = json.loads(request_path.read_text(encoding="utf-8"))
        return SttWorkerRequest.model_validate(payload)
    except (OSError, json.JSONDecodeError, ValidationError) as exc:
        raise WorkerFailure(
            "INVALID_REQUEST",
            f"Worker request is invalid: {exc}",
            details={"request_path": str(request_path)},
        ) from exc


def _validate_request_options(request: SttWorkerRequest) -> None:
    if request.device not in SUPPORTED_DEVICES:
        raise WorkerFailure(
            "UNSUPPORTED_DEVICE",
            f"Unsupported device: {request.device}",
            details={"supported": sorted(SUPPORTED_DEVICES)},
        )
    if request.compute_type not in SUPPORTED_COMPUTE_TYPES:
        raise WorkerFailure(
            "INVALID_REQUEST",
            f"Unsupported compute_type: {request.compute_type}",
            details={"supported": sorted(SUPPORTED_COMPUTE_TYPES)},
        )
    if request.vad not in SUPPORTED_VAD:
        raise WorkerFailure(
            "INVALID_REQUEST",
            f"Unsupported vad setting: {request.vad}",
            details={"supported": sorted(SUPPORTED_VAD)},
        )
    if request.mode not in SUPPORTED_MODES:
        raise WorkerFailure(
            "INVALID_REQUEST",
            f"Unsupported mode: {request.mode}",
            details={"supported": sorted(SUPPORTED_MODES)},
        )


def _import_faster_whisper() -> Any:
    try:
        return importlib.import_module("faster_whisper")
    except ImportError as exc:
        raise WorkerFailure(
            "MISSING_DEPENDENCY",
            "Python package 'faster-whisper' is not installed.",
            details={"package": "faster-whisper"},
        ) from exc


def _resolve_device(device: str) -> str:
    if device != "auto":
        return device

    try:
        ctranslate2 = importlib.import_module("ctranslate2")
        if ctranslate2.get_cuda_device_count() > 0:
            return "cuda"
    except Exception:
        pass
    return "cpu"


def _resolve_compute_type(compute_type: str, device: str) -> str:
    if compute_type != "auto":
        return compute_type
    if device == "cuda":
        return "float16"
    return "int8"


def _build_transcribe_kwargs(request: SttWorkerRequest) -> tuple[dict[str, Any], list[str]]:
    warnings: list[str] = []
    kwargs: dict[str, Any] = {
        "beam_size": 1 if request.mode == "fast" else 5,
        "vad_filter": request.vad != "off",
        "word_timestamps": request.word_timestamps,
    }
    if request.language != "auto":
        kwargs["language"] = request.language
    if request.vad == "aggressive":
        kwargs["vad_parameters"] = {"min_silence_duration_ms": 300}
    if request.mode == "quality":
        warnings.append("quality mode currently uses balanced beam settings.")
    return kwargs, warnings


def _convert_segment(segment: Any) -> SttProviderSegment | None:
    text = str(getattr(segment, "text", "")).strip()
    if not text:
        return None
    start_sec = max(0.0, float(segment.start))
    end_sec = float(segment.end)
    if end_sec <= start_sec:
        return None
    words = []
    for word in getattr(segment, "words", None) or []:
        word_start = max(0.0, float(word.start))
        word_end = max(word_start, float(word.end))
        raw_prob = getattr(word, "probability", None)
        confidence = max(0.0, min(1.0, float(raw_prob))) if raw_prob is not None else None
        words.append(
            ProviderWord(
                start_sec=word_start,
                end_sec=word_end,
                text=str(getattr(word, "word", "")),
                confidence=confidence,
            )
        )
    return SttProviderSegment(
        start_sec=start_sec,
        end_sec=end_sec,
        text=text,
        confidence=None,
        words=words,
    )


def _write_error_response(
    response_path: Path,
    *,
    code: str,
    message: str,
    retryable: bool,
    details: dict[str, Any],
) -> None:
    error = WorkerErrorResponse(
        error={
            "code": code,
            "message": message,
            "retryable": retryable,
            "details": details,
            "stderr_tail": "",
        }
    )
    _write_json(response_path, error.model_dump(mode="json"))


def _write_json(response_path: Path, payload: dict[str, Any]) -> None:
    response_path.parent.mkdir(parents=True, exist_ok=True)
    response_path.write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding="utf-8")


def _log_error(code: str, message: str) -> None:
    print(f"{code}: {message}", file=sys.stderr)


if __name__ == "__main__":
    raise SystemExit(main())
