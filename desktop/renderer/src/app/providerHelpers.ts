import type { ConfigViewModel, ProviderStatus } from "../../../shared/contracts/types";

const PROVIDER_LABEL_KEYS: Record<string, string> = {
  "local-faster-whisper": "Local Faster Whisper",
  "local-whisper-cpp": "Local whisper.cpp",
  "api-openai-transcription": "OpenAI Transcription API",
  "local-nllb-ct2": "Local NLLB Translation",
  "web-bing": "Bing Web Translation",
  "web-google": "Google Web Translation",
  "api-openai-chat": "OpenAI-compatible Translation API"
};

export function outputTypeNeedsTranslation(outputType: ConfigViewModel["outputType"]): boolean {
  return outputType === "translated_srt" || outputType === "bilingual_srt";
}

export function providerCanRun(provider: ProviderStatus): boolean {
  if (!provider.enabled || provider.state !== "available") {
    return false;
  }
  return provider.kind !== "api" || provider.checkMode === "live";
}

export function providerNameFromId(
  id: string,
  t: (key: string) => string,
  fallback = id
): string {
  return t(PROVIDER_LABEL_KEYS[id] ?? fallback);
}

export function providerDisplayName(
  provider: ProviderStatus,
  t: (key: string) => string
): string {
  return providerNameFromId(provider.id, t, provider.id);
}
