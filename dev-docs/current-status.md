# Current Project Status

Last updated: 2026-12-08

## Summary

Fast Sub is a local-first desktop media subtitle and dubbing workbench built with an Electron UI (`desktop/`), a Go core & loopback daemon (`cmd/fast-sub-go`, `internal/`), and Python AI workers (`src/fast_sub`, `src/fast_sub_workers`).

- **Public Release Baseline (`v0.13.2`)**: Windows x64 installer / portable zip and macOS arm64 preview dmg have packaged smoke records. Round 14 (out-of-ASAR web-translation JS helper) and Round 15 (detect-only native dependency checks, custom FFmpeg folder selection, bundled Windows `aria2c`) are merged on `master`.
- **Current Feature Branch (`feat/ui-v2-watch-studio`)**: Round 16 (Personal Watch Studio & Cross-Lingual Dubbing) is active, with **Unit 16.1 (Mock-First UI v2)** completed and verified. Backend wiring (`uv` isolated dubbing runtime, segmented Model Store, Layer 1/2 Context Polish, and serial VRAM dubbing) is specified in [`iterations/round16-v2-watch-studio-and-dubbing.md`](iterations/round16-v2-watch-studio-and-dubbing.md).

## Current Release Constraints

- Models are not bundled with installers; they are installed on demand into the local model store.
- FFmpeg / FFprobe are not bundled; missing FFmpeg does not block launching the app and only gates transcription / burn-in at job creation time.
- Windows builds are unsigned; macOS builds are ad-hoc signed and unnotarized until Developer ID signing is configured.
- Real external OpenAI / Bing / Google provider checks remain manual release validation; automated tests use deterministic mocks.

## Key Documentation Pointers

- Agent entrypoint: [`../AGENTS.md`](../AGENTS.md)
- Active tracker & milestone index: [`ui-docs/project-tracker.md`](ui-docs/project-tracker.md)
- Active Round 16 spec: [`iterations/round16-v2-watch-studio-and-dubbing.md`](iterations/round16-v2-watch-studio-and-dubbing.md)
- Hand-written daemon API contract: [`go-docs/specs/daemon-api.md`](go-docs/specs/daemon-api.md)
- Desktop UI architecture & tokens: [`ui-docs/architecture.md`](ui-docs/architecture.md), [`ui-docs/ui-context.md`](ui-docs/ui-context.md)
- User help & release notes: [`../help-docs/help/README.md`](../help-docs/help/README.md), [`../help-docs/help/release-notes.md`](../help-docs/help/release-notes.md)
- Release validation & checklist: [`release/validation.md`](release/validation.md), [`../desktop-tests/round13-release-checklist.md`](../desktop-tests/round13-release-checklist.md)
- Historical tracker & completed rounds: [`archive/history/ui-tracker-rounds-11-15.md`](archive/history/ui-tracker-rounds-11-15.md), [`archive/python-rounds/`](archive/python-rounds/)
