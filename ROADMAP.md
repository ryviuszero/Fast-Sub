# Roadmap

Fast Sub is evolving from a local-first subtitle workbench (`0.13.x`) into a personal Drop-to-Run watch & cross-lingual dubbing studio (`v2`). Detailed specs live in `dev-docs/`.

## Current (`0.13.2` Baseline)

- Electron desktop app backed by the Go local daemon and native `whisper.cpp` / Python workers.
- Detect-only FFmpeg / FFprobe discovery with custom directory picker and bundled Windows `aria2c`.
- Out-of-ASAR Node helper for keyless Bing / Google short-subtitle web translation.
- Mock-First v2 UI preview (`WatchStudio`, 3-step onboarding + Capability Packs, Context Polish UI) ready on `feat/ui-v2-watch-studio`.

## Next (Round 16 Execution Units)

- **16.2 Slim Runtime & Model Store**: On-demand `uv` isolated AI workers, 8-stream SHA-256 segmented downloads with HF/ModelScope mirrors, VRAM fit probe, and hardlink weight reuse.
- **16.3 Context Post-Processing**: Layer 1 offline subtitle cleanup rules + Layer 2 local `Ollama` / BYOK OpenAI-compatible context batching with glossary & timing constraints.
- **16.4 Serial Dubbing Pipeline**: `BSRoformer` vocal/BGM split + cross-lingual voice cloning (`IndexTTS-2.5` / `CosyVoice 3` / `Seed-VC`), single-line re-dub, and `ffmpeg -c:v copy` lossless MKV export.

## Later

- Windows code signing and macOS Developer ID signing / notarization for external distribution.
- Automated API/reference refresh under `dev-docs/api/`.
- Optional cleanup of legacy standalone Python CLI benchmark surface once Go/worker parity is finalized.

## Non-Goals

- Bundling multi-gigabyte ASR, translation, or TTS model weights inside installers.
- Silent uploads to remote API or web providers without explicit user confirmation.
