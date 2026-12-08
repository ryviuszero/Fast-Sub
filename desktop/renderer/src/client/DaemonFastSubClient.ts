import type {
  ConfigViewModel,
  CreateJobRequest,
  EnvironmentStatus,
  FastSubClient,
  FFmpegPackageManager,
  HealthStatus,
  JobDetail,
  JobEvent,
  JobEventHandlers,
  JobLogEntry,
  JobResult,
  JobSummary,
  LocalDataCleanupResult,
  LocalDataCleanupTarget,
  LocalWeightScanResult,
  ModelStatus,
  ProviderStatus,
  StudioSubtitleCue,
  SubtitlePolishRequest,
  SubtitlePolishResult,
  SubtitleReadResult,
  SubtitleWriteResult
} from "../../../shared/contracts/types";

type SubscribeFn = (jobId: string, handlers: JobEventHandlers) => () => void;

export interface FastSubClientBridge {
  health(): Promise<HealthStatus>;
  version(): Promise<string>;
  getEnvironmentStatus(): Promise<EnvironmentStatus>;
  checkNativeDependencies(): Promise<EnvironmentStatus>;
  repairDaemon(): Promise<EnvironmentStatus>;
  installFFmpeg(): Promise<EnvironmentStatus>;
  installFFmpegWithPackageManager(manager: FFmpegPackageManager): Promise<EnvironmentStatus>;
  chooseFFmpegDirectory(): Promise<EnvironmentStatus>;
  clearFFmpegDirectory(): Promise<EnvironmentStatus>;
  installProviderDependency(providerId: string): Promise<ProviderStatus>;
  getConfig(): Promise<ConfigViewModel>;
  updateConfig(patch: Partial<ConfigViewModel>): Promise<ConfigViewModel>;
  saveProviderSecret(providerId: string, alias: string, rawSecret: string): Promise<ConfigViewModel>;
  deleteProviderSecret(providerId: string, alias: string): Promise<ConfigViewModel>;
  listModels(): Promise<ModelStatus[]>;
  installModel(modelId: string): Promise<ModelStatus>;
  createModelInstallJob(modelId: string): Promise<JobDetail>;
  verifyModel(modelId: string): Promise<ModelStatus>;
  removeModel(modelId: string): Promise<ModelStatus>;
  scanLocalWeights?(apply?: boolean): Promise<LocalWeightScanResult>;
  readSubtitleFile?(path: string): Promise<SubtitleReadResult>;
  writeSubtitleFile?(path: string, cues: StudioSubtitleCue[], overwrite?: boolean): Promise<SubtitleWriteResult>;
  polishSubtitles?(request: SubtitlePolishRequest): Promise<SubtitlePolishResult>;
  listProviders(): Promise<ProviderStatus[]>;
  testProvider(providerId: string, mode: "static" | "live"): Promise<ProviderStatus>;
  createJob(request: CreateJobRequest): Promise<JobDetail>;
  listJobs(): Promise<JobSummary[]>;
  getJob(jobId: string): Promise<JobDetail>;
  cancelJob(jobId: string): Promise<JobDetail>;
  cancelAllJobs(): Promise<JobSummary[]>;
  getJobResult(jobId: string): Promise<JobResult>;
  getJobLogs(jobId: string): Promise<JobLogEntry[]>;
  deleteJob(jobId: string): Promise<void>;
  cleanupLocalData(target: LocalDataCleanupTarget): Promise<LocalDataCleanupResult>;
  subscribeJobEvents: SubscribeFn;
}

export class DaemonFastSubClient implements FastSubClient {
  constructor(private readonly bridge: FastSubClientBridge) {}

  health(): Promise<HealthStatus> { return this.bridge.health(); }
  version(): Promise<string> { return this.bridge.version(); }
  getEnvironmentStatus(): Promise<EnvironmentStatus> { return this.bridge.getEnvironmentStatus(); }
  checkNativeDependencies(): Promise<EnvironmentStatus> { return this.bridge.checkNativeDependencies(); }
  repairDaemon(): Promise<EnvironmentStatus> { return this.bridge.repairDaemon(); }
  installFFmpeg(): Promise<EnvironmentStatus> { return this.bridge.installFFmpeg(); }
  installFFmpegWithPackageManager(manager: FFmpegPackageManager): Promise<EnvironmentStatus> { return this.bridge.installFFmpegWithPackageManager(manager); }
  chooseFFmpegDirectory(): Promise<EnvironmentStatus> { return this.bridge.chooseFFmpegDirectory(); }
  clearFFmpegDirectory(): Promise<EnvironmentStatus> { return this.bridge.clearFFmpegDirectory(); }
  installProviderDependency(providerId: string): Promise<ProviderStatus> { return this.bridge.installProviderDependency(providerId); }
  getConfig(): Promise<ConfigViewModel> { return this.bridge.getConfig(); }
  updateConfig(patch: Partial<ConfigViewModel>): Promise<ConfigViewModel> { return this.bridge.updateConfig(patch); }
  saveProviderSecret(providerId: string, alias: string, rawSecret: string): Promise<ConfigViewModel> { return this.bridge.saveProviderSecret(providerId, alias, rawSecret); }
  deleteProviderSecret(providerId: string, alias: string): Promise<ConfigViewModel> { return this.bridge.deleteProviderSecret(providerId, alias); }
  listModels(): Promise<ModelStatus[]> { return this.bridge.listModels(); }
  installModel(modelId: string): Promise<ModelStatus> { return this.bridge.installModel(modelId); }
  createModelInstallJob(modelId: string): Promise<JobDetail> { return this.bridge.createModelInstallJob(modelId); }
  verifyModel(modelId: string): Promise<ModelStatus> { return this.bridge.verifyModel(modelId); }
  removeModel(modelId: string): Promise<ModelStatus> { return this.bridge.removeModel(modelId); }
  scanLocalWeights(apply = true): Promise<LocalWeightScanResult> {
    return this.bridge.scanLocalWeights
      ? this.bridge.scanLocalWeights(apply)
      : Promise.resolve({ scannedRoots: [], matches: [], reusedCount: 0, savedBytes: 0 });
  }
  readSubtitleFile(path: string): Promise<SubtitleReadResult> {
    if (!this.bridge.readSubtitleFile) {
      return Promise.reject(new Error("readSubtitleFile unavailable"));
    }
    return this.bridge.readSubtitleFile(path);
  }
  writeSubtitleFile(path: string, cues: StudioSubtitleCue[], overwrite = true): Promise<SubtitleWriteResult> {
    if (!this.bridge.writeSubtitleFile) {
      return Promise.reject(new Error("writeSubtitleFile unavailable"));
    }
    return this.bridge.writeSubtitleFile(path, cues, overwrite);
  }
  polishSubtitles(request: SubtitlePolishRequest): Promise<SubtitlePolishResult> {
    if (!this.bridge.polishSubtitles) {
      return Promise.reject(new Error("polishSubtitles unavailable"));
    }
    return this.bridge.polishSubtitles(request);
  }
  listProviders(): Promise<ProviderStatus[]> { return this.bridge.listProviders(); }
  testProvider(providerId: string, mode: "static" | "live"): Promise<ProviderStatus> { return this.bridge.testProvider(providerId, mode); }
  createJob(request: CreateJobRequest): Promise<JobDetail> { return this.bridge.createJob(request); }
  listJobs(): Promise<JobSummary[]> { return this.bridge.listJobs(); }
  getJob(jobId: string): Promise<JobDetail> { return this.bridge.getJob(jobId); }
  cancelJob(jobId: string): Promise<JobDetail> { return this.bridge.cancelJob(jobId); }
  cancelAllJobs(): Promise<JobSummary[]> { return this.bridge.cancelAllJobs(); }
  getJobResult(jobId: string): Promise<JobResult> { return this.bridge.getJobResult(jobId); }
  getJobLogs(jobId: string): Promise<JobLogEntry[]> { return this.bridge.getJobLogs(jobId); }
  deleteJob(jobId: string): Promise<void> { return this.bridge.deleteJob(jobId); }
  cleanupLocalData(target: LocalDataCleanupTarget): Promise<LocalDataCleanupResult> { return this.bridge.cleanupLocalData(target); }
  subscribeJobEvents(jobId: string, handlers: JobEventHandlers): () => void {
    return this.bridge.subscribeJobEvents(jobId, handlers);
  }
}

export function isJobEvent(value: unknown): value is JobEvent {
  return value !== null && typeof value === "object" && "type" in value;
}
