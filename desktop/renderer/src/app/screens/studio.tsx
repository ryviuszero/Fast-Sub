import { useEffect, useMemo, useRef, useState } from "react";
import type { MouseEvent } from "react";
import { Chip, Chrome, Divider, Footer, KV, Segment, Tabs, Toggle } from "../components";
import { useT } from "../i18n";
import type { RenderProps } from "../types";

type SampleId = "anime" | "drama";
type AudioTrackMode = "original" | "voice_over" | "full_dub";
type PolishEngine = "ollama" | "byok";
type PolishTone = "natural" | "anime" | "dub_compact";
type ExportFormatChoice = "mkv" | "mp4" | "srt";

interface StudioCue {
  id: string;
  start: number;
  end: number;
  speakerId: string;
  speakerLabelKey: string;
  sourceText: string;
  targetTextKey: string;
  polishedTextKey: string;
  initialOverflowSec: number;
}

interface StudioSpeaker {
  id: string;
  labelKey: string;
  roleHintKey: string;
  refDurationSec: string;
  defaultModel: string;
}

interface StudioSample {
  id: SampleId;
  tabLabelKey: string;
  fileName: string;
  langPairLabelKey: string;
  durationSec: number;
  defaultGlossary: string;
  ruleSummaryKey: string;
  speakers: StudioSpeaker[];
  cues: StudioCue[];
}

const STUDIO_SAMPLES: Record<SampleId, StudioSample> = {
  anime: {
    id: "anime",
    tabLabelKey: "Sample preset anime",
    fileName: "ep04_frieren_sample.mkv",
    langPairLabelKey: "Sample anime lang pair",
    durationSec: 24,
    defaultGlossary: "Frieren=芙莉莲, Himmel=辛美尔",
    ruleSummaryKey: "Layer1 anime cleaned summary",
    speakers: [
      {
        id: "frieren",
        labelKey: "Speaker frieren",
        roleHintKey: "Speaker frieren hint",
        refDurationSec: "6.2s",
        defaultModel: "IndexTTS-2.5"
      },
      {
        id: "himmel",
        labelKey: "Speaker himmel",
        roleHintKey: "Speaker himmel hint",
        refDurationSec: "5.4s",
        defaultModel: "IndexTTS-2.5"
      }
    ],
    cues: [
      {
        id: "a1",
        start: 0,
        end: 5.8,
        speakerId: "frieren",
        speakerLabelKey: "Speaker frieren",
        sourceText: "人の心なんて、千年も生きたって分かりっこないよ。",
        targetTextKey: "Anime cue 1 target",
        polishedTextKey: "Anime cue 1 polished",
        initialOverflowSec: 0
      },
      {
        id: "a2",
        start: 5.8,
        end: 11.6,
        speakerId: "himmel",
        speakerLabelKey: "Speaker himmel",
        sourceText: "それでも、知ろうとする時間が一番楽しいんじゃないかな。",
        targetTextKey: "Anime cue 2 target",
        polishedTextKey: "Anime cue 2 polished",
        initialOverflowSec: 0
      },
      {
        id: "a3",
        start: 11.6,
        end: 17.2,
        speakerId: "frieren",
        speakerLabelKey: "Speaker frieren",
        sourceText: "ほんとに、あんたたち勇者パーティーは妙なことばかり言う。",
        targetTextKey: "Anime cue 3 target",
        polishedTextKey: "Anime cue 3 polished",
        initialOverflowSec: 0.6
      },
      {
        id: "a4",
        start: 17.2,
        end: 24,
        speakerId: "himmel",
        speakerLabelKey: "Speaker himmel",
        sourceText: "またいつか、同じ花畑を見に行こう、フリーレン。",
        targetTextKey: "Anime cue 4 target",
        polishedTextKey: "Anime cue 4 polished",
        initialOverflowSec: 0
      }
    ]
  },
  drama: {
    id: "drama",
    tabLabelKey: "Sample preset drama",
    fileName: "severance_s02_clip.mkv",
    langPairLabelKey: "Sample drama lang pair",
    durationSec: 24,
    defaultGlossary: "Cold Harbor=冷港, Ms. Casey=凯西女士",
    ruleSummaryKey: "Layer1 drama cleaned summary",
    speakers: [
      {
        id: "mark",
        labelKey: "Speaker mark",
        roleHintKey: "Speaker mark hint",
        refDurationSec: "5.8s",
        defaultModel: "Fun-CosyVoice 3.0"
      },
      {
        id: "helly",
        labelKey: "Speaker helly",
        roleHintKey: "Speaker helly hint",
        refDurationSec: "6.5s",
        defaultModel: "IndexTTS-2.5"
      }
    ],
    cues: [
      {
        id: "d1",
        start: 0,
        end: 6,
        speakerId: "mark",
        speakerLabelKey: "Speaker mark",
        sourceText: "Did you actually finish refining Cold Harbor before five?",
        targetTextKey: "Drama cue 1 target",
        polishedTextKey: "Drama cue 1 polished",
        initialOverflowSec: 0
      },
      {
        id: "d2",
        start: 6,
        end: 12,
        speakerId: "helly",
        speakerLabelKey: "Speaker helly",
        sourceText: "Barely. My outie wouldn't recognize half the numbers on that screen.",
        targetTextKey: "Drama cue 2 target",
        polishedTextKey: "Drama cue 2 polished",
        initialOverflowSec: 0
      },
      {
        id: "d3",
        start: 12,
        end: 18.2,
        speakerId: "mark",
        speakerLabelKey: "Speaker mark",
        sourceText: "Keep your voice down, Ms. Casey is walking past the wellness corridor.",
        targetTextKey: "Drama cue 3 target",
        polishedTextKey: "Drama cue 3 polished",
        initialOverflowSec: 0.5
      },
      {
        id: "d4",
        start: 18.2,
        end: 24,
        speakerId: "helly",
        speakerLabelKey: "Speaker helly",
        sourceText: "Then let's stop whispering and look busy.",
        targetTextKey: "Drama cue 4 target",
        polishedTextKey: "Drama cue 4 polished",
        initialOverflowSec: 0
      }
    ]
  }
};

const WAVE_HEIGHTS = [
  28, 46, 72, 54, 86, 64, 38, 82, 92, 58, 44, 76,
  66, 88, 52, 74, 40, 68, 84, 56, 48, 70, 42, 34
];

function formatSeconds(sec: number): string {
  const clamped = Math.max(0, sec);
  const mins = Math.floor(clamped / 60);
  const rem = clamped - mins * 60;
  return `${String(mins).padStart(2, "0")}:${rem.toFixed(1).padStart(4, "0")}`;
}

export function WatchStudio(props: RenderProps) {
  const t = useT();
  const { config, jobs, activeJob, openProviderSettings, setScreen, updateConfig } = props;

  const [sampleId, setSampleId] = useState<SampleId>("anime");
  const sample = STUDIO_SAMPLES[sampleId];

  const [trackMode, setTrackMode] = useState<AudioTrackMode>(() => {
    if (config.dubbingMode === "voice_over" || config.dubbingMode === "full_dub") {
      return config.dubbingMode;
    }
    return "voice_over";
  });
  const [playing, setPlaying] = useState(false);
  const [currentTime, setCurrentTime] = useState(12.2);
  const [duckDb, setDuckDb] = useState(-14);
  const [dubGain, setDubGain] = useState(100);
  const [bgmMix, setBgmMix] = useState(85);
  const [inspectorTab, setInspectorTab] = useState(0);

  const [cueEdits, setCueEdits] = useState<Record<string, string>>({});
  const [resolvedOverflowIds, setResolvedOverflowIds] = useState<Record<string, boolean>>({});
  const [redubStatus, setRedubStatus] = useState<Record<string, "idle" | "running" | "done">>({});
  const [speakerModels, setSpeakerModels] = useState<Record<string, string>>({
    frieren: "IndexTTS-2.5",
    himmel: "IndexTTS-2.5",
    mark: "Fun-CosyVoice 3.0",
    helly: "IndexTTS-2.5"
  });
  const [speakerSpeedIdx, setSpeakerSpeedIdx] = useState<Record<string, number>>({});
  const [speakerEmotion, setSpeakerEmotion] = useState<Record<string, boolean>>({
    frieren: true,
    himmel: true,
    mark: true,
    helly: true
  });

  const [rulesState, setRulesState] = useState({
    skipBlanketDenoise: true,
    sceneVadClamp: true,
    hallucinationFilter: true,
    particleRegroup: true
  });
  const [polishEngine, setPolishEngine] = useState<PolishEngine>(
    config.contextPolishMode === "api_byok" ? "byok" : "ollama"
  );
  const [polishTone, setPolishTone] = useState<PolishTone>(config.contextPolishPreset ?? "natural");
  const [glossaryText, setGlossaryText] = useState<Record<SampleId, string>>({
    anime: STUDIO_SAMPLES.anime.defaultGlossary,
    drama: STUDIO_SAMPLES.drama.defaultGlossary
  });
  const [polishApplied, setPolishApplied] = useState<Record<SampleId, boolean>>({
    anime: false,
    drama: false
  });
  const [prePolishSnapshot, setPrePolishSnapshot] = useState<Record<string, string>>({});
  const [byokConfirmOpen, setByokConfirmOpen] = useState(false);

  const [exportOpen, setExportOpen] = useState(false);
  const [exportFormat, setExportFormat] = useState<ExportFormatChoice>("mkv");
  const [exportState, setExportState] = useState<"idle" | "running" | "done">("idle");

  const timersRef = useRef<number[]>([]);

  useEffect(() => {
    return () => {
      for (const timer of timersRef.current) {
        window.clearTimeout(timer);
      }
      timersRef.current = [];
    };
  }, []);

  useEffect(() => {
    if (!playing) {
      return;
    }
    const timer = window.setInterval(() => {
      setCurrentTime((prev) => {
        const next = prev + 0.2;
        return next >= sample.durationSec ? 0 : Number(next.toFixed(1));
      });
    }, 200);
    return () => window.clearInterval(timer);
  }, [playing, sample.durationSec]);

  const activeCue = useMemo(() => {
    return sample.cues.find((cue) => currentTime >= cue.start && currentTime < cue.end) ?? sample.cues[0];
  }, [currentTime, sample.cues]);

  const cueTextFor = (cue: StudioCue) => {
    if (cueEdits[cue.id] !== undefined) {
      return cueEdits[cue.id];
    }
    return t(cue.targetTextKey);
  };

  const handleTrackSwitch = (index: number) => {
    const modes: AudioTrackMode[] = ["original", "voice_over", "full_dub"];
    const next = modes[index] ?? "original";
    setTrackMode(next);
    void updateConfig({
      dubbingMode: next === "original" ? "subtitle_only" : next
    });
  };

  const handleSampleSwitch = (index: number) => {
    const nextSample: SampleId = index === 1 ? "drama" : "anime";
    setSampleId(nextSample);
    setPlaying(false);
    setCurrentTime(12.2);
  };

  const handleScrub = (event: MouseEvent<HTMLDivElement>) => {
    const rect = event.currentTarget.getBoundingClientRect();
    if (rect.width <= 0) {
      return;
    }
    const ratio = Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width));
    setCurrentTime(Number((ratio * sample.durationSec).toFixed(1)));
  };

  const triggerSingleRedub = (cue: StudioCue) => {
    setRedubStatus((current) => ({ ...current, [cue.id]: "running" }));
    const timer = window.setTimeout(() => {
      setRedubStatus((current) => ({ ...current, [cue.id]: "done" }));
      setResolvedOverflowIds((current) => ({ ...current, [cue.id]: true }));
      if (cue.initialOverflowSec > 0 && cueEdits[cue.id] === undefined) {
        setCueEdits((current) => ({ ...current, [cue.id]: t(cue.polishedTextKey) }));
      }
    }, 180);
    timersRef.current.push(timer);
  };

  const applyContextPolish = () => {
    const snapshot: Record<string, string> = {};
    const nextEdits: Record<string, string> = {};
    const nextResolved: Record<string, boolean> = {};
    for (const cue of sample.cues) {
      snapshot[cue.id] = cueEdits[cue.id] ?? t(cue.targetTextKey);
      nextEdits[cue.id] = t(cue.polishedTextKey);
      nextResolved[cue.id] = true;
    }
    setPrePolishSnapshot((current) => ({ ...current, ...snapshot }));
    setCueEdits((current) => ({ ...current, ...nextEdits }));
    setResolvedOverflowIds((current) => ({ ...current, ...nextResolved }));
    setPolishApplied((current) => ({ ...current, [sample.id]: true }));
    void updateConfig({
      contextPolishMode: polishEngine === "byok" ? "api_byok" : "local_ollama",
      contextPolishPreset: polishTone
    });
  };

  const undoContextPolish = () => {
    setCueEdits((current) => {
      const next = { ...current };
      for (const cue of sample.cues) {
        if (prePolishSnapshot[cue.id] !== undefined) {
          next[cue.id] = prePolishSnapshot[cue.id];
        } else {
          delete next[cue.id];
        }
      }
      return next;
    });
    setResolvedOverflowIds((current) => {
      const next = { ...current };
      for (const cue of sample.cues) {
        if (redubStatus[cue.id] !== "done") {
          delete next[cue.id];
        }
      }
      return next;
    });
    setPolishApplied((current) => ({ ...current, [sample.id]: false }));
  };

  const handleRunPolish = () => {
    if (polishEngine === "byok") {
      setByokConfirmOpen(true);
      return;
    }
    applyContextPolish();
  };

  const startExport = () => {
    setExportState("running");
    const timer = window.setTimeout(() => {
      setExportState("done");
    }, 220);
    timersRef.current.push(timer);
  };

  const trackIndex = trackMode === "original" ? 0 : trackMode === "voice_over" ? 1 : 2;
  const activeTrackLabel = trackMode === "original"
    ? t("Track original")
    : trackMode === "voice_over"
      ? `${t("Track voice over")} (${duckDb} dB)`
      : `${t("Track full dub")} · ${t("BGM preserved tag")}`;
  const overflowCue = sample.cues.find((cue) => cue.initialOverflowSec > 0) ?? sample.cues[2];
  const progressPct = Math.round((currentTime / sample.durationSec) * 100);
  const exportedName = exportFormat === "mkv"
    ? sample.fileName.replace(/\.[^.]+$/, ".dubbed.mkv")
    : exportFormat === "mp4"
      ? sample.fileName.replace(/\.[^.]+$/, ".dubbed.mp4")
      : sample.fileName.replace(/\.[^.]+$/, ".bilingual.srt");

  return (
    <div className="wf">
      <Chrome
        back
        onBack={() => setScreen("main-empty")}
        right={(
          <>
            <Segment
              items={[t("Sample preset anime"), t("Sample preset drama")]}
              active={sampleId === "drama" ? 1 : 0}
              onSelect={handleSampleSwitch}
            />
            <span className="spacer" />
            <Chip tone={polishEngine === "byok" ? "warn" : "ok"}>
              {polishEngine === "byok" ? t("BYOK text only mode") : t("Pure local inference")}
            </Chip>
            <button
              className="btn sm primary"
              onClick={() => {
                setExportState("idle");
                setExportOpen(true);
              }}
              type="button"
            >
              {t("Lossless export action")}
            </button>
          </>
        )}
      />

      <main className="studio-shell">
        <section className="studio-stage">
          <div className="studio-viewport" aria-label={t("Watch studio viewport")}>
            <div className="studio-viewport-top">
              <div className="row gap-8 mid wrap">
                <span className="mono">{sample.fileName}</span>
                <span className="studio-badge">{t(sample.langPairLabelKey)}</span>
              </div>
              <div className="row gap-6 mid wrap">
                <span className="studio-badge studio-badge-track">{activeTrackLabel}</span>
                <span className="studio-badge">{t(activeCue.speakerLabelKey)}</span>
              </div>
            </div>

            <div className="studio-wave" aria-hidden="true">
              {WAVE_HEIGHTS.map((height, index) => {
                const factor = trackMode === "original"
                  ? 0.68
                  : trackMode === "voice_over"
                    ? index % 2 === 0 ? 0.96 : 0.42
                    : index % 3 === 0 ? 0.88 : 0.72;
                const barHeight = Math.round(height * factor);
                const highlighted = Math.abs((index / WAVE_HEIGHTS.length) * 100 - progressPct) < 12;
                return (
                  <span
                    key={index}
                    className={`studio-wave-bar ${highlighted ? "active" : ""} ${trackMode}`}
                    style={{ height: `${barHeight}%` }}
                  />
                );
              })}
            </div>

            <div className="studio-captions">
              <strong className="studio-caption-target">{cueTextFor(activeCue)}</strong>
              <span className="studio-caption-source mono">{activeCue.sourceText}</span>
            </div>
          </div>

          <section className="panel paper-muted studio-transport">
            <div className="between wrap gap-8">
              <div className="row gap-8 mid wrap">
                <button
                  className="btn sm primary"
                  onClick={() => setPlaying((current) => !current)}
                  type="button"
                >
                  {playing ? `❚❚ ${t("Pause preview")}` : `▶ ${t("Play preview")}`}
                </button>
                <button
                  className="btn sm ghost"
                  onClick={() => {
                    setCurrentTime(activeCue.start);
                    setPlaying(true);
                  }}
                  type="button"
                >
                  {t("Replay current cue")}
                </button>
                <span className="mono">{formatSeconds(currentTime)} / {formatSeconds(sample.durationSec)}</span>
              </div>
              <div className="row gap-8 mid wrap">
                <span className="caption">{t("AB track label")}</span>
                <Segment
                  items={[t("Track original"), t("Track voice over"), t("Track full dub")]}
                  active={trackIndex}
                  onSelect={handleTrackSwitch}
                />
              </div>
            </div>

            <div
              aria-label={t("Timeline scrubber")}
              className="studio-scrubber"
              onClick={handleScrub}
              role="slider"
              aria-valuemin={0}
              aria-valuemax={sample.durationSec}
              aria-valuenow={Math.round(currentTime)}
            >
              <div className="progress accent">
                <i style={{ width: `${progressPct}%` }} />
              </div>
              <div className="studio-cue-ticks">
                {sample.cues.map((cue) => (
                  <button
                    key={cue.id}
                    className={`studio-cue-tick ${cue.id === activeCue.id ? "active" : ""}`}
                    onClick={(event) => {
                      event.stopPropagation();
                      setCurrentTime(cue.start);
                    }}
                    type="button"
                  >
                    {t(cue.speakerLabelKey)}
                  </button>
                ))}
              </div>
            </div>
          </section>

          <section className="panel studio-mix">
            {trackMode === "voice_over" && (
              <div className="two-col">
                <label>
                  <span>{t("Original ducking level")}: {duckDb} dB</span>
                  <input
                    max={-6}
                    min={-24}
                    onChange={(event) => setDuckDb(Number(event.currentTarget.value))}
                    step={1}
                    type="range"
                    value={duckDb}
                  />
                </label>
                <label>
                  <span>{t("Dub volume boost")}: {dubGain}%</span>
                  <input
                    max={120}
                    min={60}
                    onChange={(event) => setDubGain(Number(event.currentTarget.value))}
                    step={5}
                    type="range"
                    value={dubGain}
                  />
                </label>
              </div>
            )}
            {trackMode === "full_dub" && (
              <div className="two-col">
                <label>
                  <span>{t("BGM preservation ratio")}: {bgmMix}%</span>
                  <input
                    max={100}
                    min={0}
                    onChange={(event) => setBgmMix(Number(event.currentTarget.value))}
                    step={5}
                    type="range"
                    value={bgmMix}
                  />
                </label>
                <div className="col gap-6">
                  <span className="api-label">{t("Clone timbre summary label")}</span>
                  <span className="caption no-margin">{t("Clone timbre summary detail")}</span>
                </div>
              </div>
            )}
            {trackMode === "original" && (
              <div className="between wrap gap-8">
                <strong>{t("Original track hint title")}</strong>
                <span className="caption no-margin">{t("Original track hint body")}</span>
              </div>
            )}
            <Divider />
            <div className="between wrap gap-8">
              <span className="caption mono no-margin">{t("Serial VRAM pipeline readout")}</span>
              <Chip tone="ok">{t("VRAM serial safe")}</Chip>
            </div>
          </section>
        </section>

        <aside className="studio-inspector panel">
          <Tabs
            items={[t("Tab dialogue"), t("Tab characters"), t("Tab context polish")]}
            active={inspectorTab}
            onSelect={setInspectorTab}
          />
          <div className="studio-inspector-body">
            {inspectorTab === 0 && (
              <div className="settings-list">
                {sample.cues.map((cue) => {
                  const isActive = cue.id === activeCue.id;
                  const state = redubStatus[cue.id] ?? "idle";
                  const resolved = Boolean(resolvedOverflowIds[cue.id]);
                  const hasOverflow = cue.initialOverflowSec > 0 && !resolved;
                  return (
                    <article
                      key={cue.id}
                      className={`cue-card ${isActive ? "cue-active" : ""}`}
                      onClick={() => setCurrentTime(cue.start)}
                    >
                      <div className="between gap-6 wrap">
                        <div className="row gap-6 mid wrap">
                          <span className="mono">{formatSeconds(cue.start)} - {formatSeconds(cue.end)}</span>
                          <Chip>{t(cue.speakerLabelKey)}</Chip>
                        </div>
                        {state === "running" && <Chip tone="accent">{t("Redubbing line")}</Chip>}
                        {state === "done" && <Chip tone="ok">{t("Single line redubbed")}</Chip>}
                        {state === "idle" && hasOverflow && (
                          <Chip tone="warn">{t("Duration tight warn", { seconds: cue.initialOverflowSec })}</Chip>
                        )}
                        {state === "idle" && !hasOverflow && <Chip tone="ok">{t("Duration fit ok")}</Chip>}
                      </div>
                      <p className="caption mono no-margin">{cue.sourceText}</p>
                      <textarea
                        aria-label={t("Edit cue line label", { speaker: t(cue.speakerLabelKey) })}
                        className="cue-textarea"
                        onChange={(event) => {
                          const value = event.currentTarget.value;
                          setCueEdits((current) => ({ ...current, [cue.id]: value }));
                        }}
                        onClick={(event) => event.stopPropagation()}
                        rows={2}
                        value={cueTextFor(cue)}
                      />
                      <div className="between gap-6 wrap">
                        <span className="caption no-margin">
                          {hasOverflow ? t("Duration tight hint") : t("Cue click jump hint")}
                        </span>
                        <button
                          className="btn sm ghost"
                          disabled={state === "running"}
                          onClick={(event) => {
                            event.stopPropagation();
                            triggerSingleRedub(cue);
                          }}
                          type="button"
                        >
                          {state === "running" ? t("Redubbing line") : t("Single line redub")}
                        </button>
                      </div>
                    </article>
                  );
                })}
              </div>
            )}

            {inspectorTab === 1 && (
              <div className="settings-list">
                {sample.speakers.map((speaker) => {
                  const selectedModel = speakerModels[speaker.id] ?? speaker.defaultModel;
                  const speedIdx = speakerSpeedIdx[speaker.id] ?? 0;
                  const keepEmotion = speakerEmotion[speaker.id] ?? true;
                  return (
                    <section key={speaker.id} className="panel paper-muted col gap-8">
                      <div className="between wrap gap-6">
                        <div className="col">
                          <strong>{t(speaker.labelKey)}</strong>
                          <span className="caption">{t(speaker.roleHintKey)}</span>
                        </div>
                        <Chip tone="ok">{t("Reference clean stem", { duration: speaker.refDurationSec })}</Chip>
                      </div>
                      <label>
                        {t("Voice clone model")}
                        <select
                          aria-label={t("Voice clone model for", { speaker: t(speaker.labelKey) })}
                          onChange={(event) => setSpeakerModels((current) => ({ ...current, [speaker.id]: event.currentTarget.value }))}
                          value={selectedModel}
                        >
                          <option value="IndexTTS-2.5">IndexTTS-2.5 ({t("Emotion match")})</option>
                          <option value="Fun-CosyVoice 3.0">Fun-CosyVoice 3.0 ({t("Cross lingual clear")})</option>
                          <option value="Seed-VC Zero-Shot">Seed-VC Zero-Shot ({t("Timbre conversion")})</option>
                          <option value="keep-original">{t("Keep original mute dub")}</option>
                        </select>
                      </label>
                      <div className="between gap-8 wrap">
                        <span className="caption">{t("Duration fit pacing")}</span>
                        <Segment
                          active={speedIdx}
                          items={[t("Auto match"), "0.9x", "1.0x", "1.15x"]}
                          onSelect={(index) => setSpeakerSpeedIdx((current) => ({ ...current, [speaker.id]: index }))}
                        />
                      </div>
                      <div className="between gap-8">
                        <span className="caption">{t("Preserve speaker emotion")}</span>
                        <Toggle
                          ariaLabel={t("Preserve speaker emotion")}
                          on={keepEmotion}
                          onClick={() => setSpeakerEmotion((current) => ({ ...current, [speaker.id]: !keepEmotion }))}
                        />
                      </div>
                    </section>
                  );
                })}
              </div>
            )}

            {inspectorTab === 2 && (
              <div className="settings-list">
                <section className="panel paper-muted col gap-8">
                  <div className="between gap-8">
                    <strong>{t("Layer1 local rules title")}</strong>
                    <Chip tone="ok">{t("Offline zero cost")}</Chip>
                  </div>
                  <div className="between gap-8">
                    <span className="caption">{t("Rule skip blanket denoise")}</span>
                    <Toggle
                      ariaLabel={t("Rule skip blanket denoise")}
                      on={rulesState.skipBlanketDenoise}
                      onClick={() => setRulesState((s) => ({ ...s, skipBlanketDenoise: !s.skipBlanketDenoise }))}
                    />
                  </div>
                  <div className="between gap-8">
                    <span className="caption">{t("Rule scene vad clamp")}</span>
                    <Toggle
                      ariaLabel={t("Rule scene vad clamp")}
                      on={rulesState.sceneVadClamp}
                      onClick={() => setRulesState((s) => ({ ...s, sceneVadClamp: !s.sceneVadClamp }))}
                    />
                  </div>
                  <div className="between gap-8">
                    <span className="caption">{t("Rule hallucination filter")}</span>
                    <Toggle
                      ariaLabel={t("Rule hallucination filter")}
                      on={rulesState.hallucinationFilter}
                      onClick={() => setRulesState((s) => ({ ...s, hallucinationFilter: !s.hallucinationFilter }))}
                    />
                  </div>
                  <div className="between gap-8">
                    <span className="caption">{t("Rule particle regroup")}</span>
                    <Toggle
                      ariaLabel={t("Rule particle regroup")}
                      on={rulesState.particleRegroup}
                      onClick={() => setRulesState((s) => ({ ...s, particleRegroup: !s.particleRegroup }))}
                    />
                  </div>
                  <p className="caption no-margin">{t(sample.ruleSummaryKey)}</p>
                </section>

                <section className="panel col gap-8">
                  <div className="between gap-8 wrap">
                    <strong>{t("Layer2 context polish title")}</strong>
                    <Segment
                      active={polishEngine === "byok" ? 1 : 0}
                      items={[t("Polish engine ollama"), t("Polish engine byok")]}
                      onSelect={(index) => setPolishEngine(index === 1 ? "byok" : "ollama")}
                    />
                  </div>

                  {polishEngine === "byok" && (
                    <section className="panel warn-panel col gap-6">
                      <p className="caption no-margin">{t("BYOK context privacy notice")}</p>
                      <div>
                        <button
                          className="link-button"
                          onClick={() => openProviderSettings("translation")}
                          type="button"
                        >
                          {t("Configure translation Provider")}
                        </button>
                      </div>
                    </section>
                  )}

                  <div className="between gap-8 wrap">
                    <span className="caption">{t("Tone preset label")}</span>
                    <Segment
                      active={polishTone === "anime" ? 1 : polishTone === "dub_compact" ? 2 : 0}
                      items={[t("Tone natural"), t("Tone anime"), t("Tone dub compact")]}
                      onSelect={(index) => setPolishTone(index === 1 ? "anime" : index === 2 ? "dub_compact" : "natural")}
                    />
                  </div>

                  <label>
                    {t("Glossary terms label")}
                    <input
                      aria-label={t("Glossary terms label")}
                      className="input"
                      onChange={(event) => {
                        const value = event.currentTarget.value;
                        setGlossaryText((current) => ({ ...current, [sample.id]: value }));
                      }}
                      value={glossaryText[sample.id]}
                    />
                  </label>

                  <div className="row gap-8 wrap end">
                    {polishApplied[sample.id] && (
                      <button className="btn sm ghost" onClick={undoContextPolish} type="button">
                        {t("Undo context polish")}
                      </button>
                    )}
                    <button className="btn sm primary" onClick={handleRunPolish} type="button">
                      {t("Run context polish")}
                    </button>
                  </div>

                  {polishApplied[sample.id] && (
                    <section className="panel ok-card polish-diff col gap-6">
                      <div className="between">
                        <strong>{t("Polish diff title")}</strong>
                        <Chip tone="ok">{t("Duration fit ok")}</Chip>
                      </div>
                      <span className="caption no-margin">
                        {t("Polish before prefix")}{prePolishSnapshot[overflowCue.id] ?? t(overflowCue.targetTextKey)}
                      </span>
                      <span className="body-strong">
                        {t("Polish after prefix")}{t(overflowCue.polishedTextKey)}
                      </span>
                    </section>
                  )}
                </section>
              </div>
            )}
          </div>
        </aside>
      </main>

      {byokConfirmOpen && (
        <div className="modal-backdrop">
          <section className="modal-card upload-confirm">
            <div className="between">
              <h2>{t("Confirm BYOK context polish title")}</h2>
              <span className="warn-symbol">!</span>
            </div>
            <p>{t("Confirm BYOK context polish body")}</p>
            <section className="panel warn-panel upload-confirm-body">
              <KV k={t("Upload content")} v={t("BYOK text only lines summary", { count: sample.cues.length })} />
              <KV k={t("Provider")} v={t("OpenAI-compatible Translation API")} />
              <KV k="API key" v="sk-••••••••••••" mono />
            </section>
            <div className="row gap-8 end upload-confirm-actions">
              <button className="btn ghost" onClick={() => setByokConfirmOpen(false)} type="button">
                {t("Cancel")}
              </button>
              <button
                className="btn primary"
                onClick={() => {
                  setByokConfirmOpen(false);
                  applyContextPolish();
                }}
                type="button"
              >
                {t("Confirm and polish")}
              </button>
            </div>
          </section>
        </div>
      )}

      {exportOpen && (
        <div className="modal-backdrop">
          <section className="modal-card">
            <div className="between">
              <h2>{t("Lossless export title")}</h2>
              <button
                aria-label={t("Cancel")}
                className="btn sm ghost"
                onClick={() => setExportOpen(false)}
                type="button"
              >
                ×
              </button>
            </div>
            <p className="caption no-margin">{t("Lossless export subtitle")}</p>

            <div className="col gap-8">
              <button
                className={`export-option ${exportFormat === "mkv" ? "selected" : ""}`}
                onClick={() => {
                  setExportFormat("mkv");
                  setExportState("idle");
                }}
                type="button"
              >
                <div className="between">
                  <strong>{t("Export MKV lossless title")}</strong>
                  <Chip tone="ok">{t("Recommended")}</Chip>
                </div>
                <span className="caption">{t("Export MKV lossless desc")}</span>
              </button>

              <button
                className={`export-option ${exportFormat === "mp4" ? "selected" : ""}`}
                onClick={() => {
                  setExportFormat("mp4");
                  setExportState("idle");
                }}
                type="button"
              >
                <div className="between">
                  <strong>{t("Export MP4 dub title")}</strong>
                </div>
                <span className="caption">{t("Export MP4 dub desc")}</span>
              </button>

              <button
                className={`export-option ${exportFormat === "srt" ? "selected" : ""}`}
                onClick={() => {
                  setExportFormat("srt");
                  setExportState("idle");
                }}
                type="button"
              >
                <div className="between">
                  <strong>{t("Export SRT only title")}</strong>
                </div>
                <span className="caption">{t("Export SRT only desc")}</span>
              </button>
            </div>

            {exportState === "running" && (
              <div className="progress accent">
                <i style={{ width: "68%" }} />
              </div>
            )}

            {exportState === "done" && (
              <section className="panel ok-card col gap-6">
                <strong>{t("Export complete ready")}</strong>
                <span className="mono">{exportedName}</span>
              </section>
            )}

            <div className="row gap-8 end">
              <button className="btn ghost" onClick={() => setExportOpen(false)} type="button">
                {t("Close")}
              </button>
              <button
                className="btn primary"
                disabled={exportState === "running"}
                onClick={startExport}
                type="button"
              >
                {exportState === "running" ? t("Exporting") : t("Start export")}
              </button>
            </div>
          </section>
        </div>
      )}

      <Footer
        activeJob={activeJob}
        jobs={jobs}
        onHistory={() => setScreen("queue-list")}
        onSettings={() => setScreen("settings-general")}
      />
    </div>
  );
}
