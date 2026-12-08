import type { ModelStatus } from "../../../shared/contracts/types";

export interface CapabilityPackDefinition {
  id: string;
  nameKey: string;
  subtitleKey: string;
  sizeLabelKey: string;
  vramFit: "smooth" | "tight";
  modelIds: string[];
}

export const capabilityPacks: CapabilityPackDefinition[] = [
  {
    id: "pack-subtitle-base",
    nameKey: "Pack subtitle base title",
    subtitleKey: "Pack subtitle base subtitle",
    sizeLabelKey: "Pack subtitle base size",
    vramFit: "smooth",
    modelIds: ["whisper-small", "nllb-200-distilled-600m-ct2-int8"]
  },
  {
    id: "pack-anime-dub",
    nameKey: "Pack anime dub title",
    subtitleKey: "Pack anime dub subtitle",
    sizeLabelKey: "Pack anime dub size",
    vramFit: "smooth",
    modelIds: ["anime-whisper-ct2-int8", "bsroformer-vocals", "indextts-2.5"]
  },
  {
    id: "pack-drama-dub",
    nameKey: "Pack drama dub title",
    subtitleKey: "Pack drama dub subtitle",
    sizeLabelKey: "Pack drama dub size",
    vramFit: "smooth",
    modelIds: ["whisper-large-v3-turbo", "bsroformer-vocals", "fun-cosyvoice-3"]
  }
];

export function summarizePackState(pack: CapabilityPackDefinition, models: ModelStatus[]) {
  const packModels = pack.modelIds
    .map((id) => models.find((model) => model.id === id))
    .filter((model): model is ModelStatus => Boolean(model));
  const readyCount = packModels.filter((model) => model.state === "ready").length;
  const installing = packModels.some((model) => model.state === "installing");
  const missingIds = packModels.filter((model) => model.state !== "ready" && model.state !== "installing").map((model) => model.id);
  const allReady = packModels.length > 0 && readyCount === packModels.length;
  return {
    packModels,
    readyCount,
    totalCount: packModels.length || pack.modelIds.length,
    installing,
    missingIds,
    allReady
  };
}
