# Roadmap

Fast Sub is evolving from a local-first subtitle workbench (`0.13.x`) into a personal Drop-to-Run watch & cross-lingual dubbing studio (`v2`). Detailed specs live in `dev-docs/`.

## Current (`0.14` on `master`)

- Electron desktop app backed by the pure Go local daemon (`fast-sub-go`) and native `whisper.cpp` / isolated `uv` workers.
- Native Go translation engine (`OpenAI`-compatible BYOK and local `Ollama` batching, plus out-of-ASAR web translation helper) with explicit upload confirmation.
- Slim model manager (`16.2`): 8-stream SHA-256 segmented downloads with HuggingFace / ModelScope mirrors, hardware/VRAM fit probe, and hardlink zero-copy local weight reuse.
- Detect-only FFmpeg / FFprobe discovery with custom directory picker and pure Go `ffmpeg -c:v copy` lossless `.mkv` / `.mp4` remuxing.
- WatchStudio + Context Post-Processing (`16.3`): real `.srt` read/edit/save endpoints, Layer 1 offline cleanup rules, Layer 2 `Ollama` / BYOK context polish with diff preview, lossless export, and sample presets.

## Next (Phase 4 · Unit 16.4)

- **16.4 Serial Dubbing Pipeline**: Isolated `uv` dubbing workers (`BSRoformer` vocal/BGM separation + cross-lingual voice cloning via `IndexTTS-2.5` / `CosyVoice 3` / `Seed-VC`), single-line re-dub regeneration, and mixed A/B dub + BGM track rendering inside WatchStudio.

## Later

- Windows code signing and macOS Developer ID signing / notarization for external distribution.
- Automated API/reference refresh under `dev-docs/api/`.
- Optional cleanup of legacy standalone Python CLI benchmark surface once Go/worker parity is finalized.

## Non-Goals

- Bundling multi-gigabyte ASR, translation, or TTS model weights inside installers.
- Silent uploads to remote API or web providers without explicit user confirmation.
