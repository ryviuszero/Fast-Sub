import { app } from "electron";
import { execFile, spawn, type ChildProcess } from "node:child_process";
import { randomUUID } from "node:crypto";
import { existsSync } from "node:fs";
import { join, resolve } from "node:path";
import { createInterface } from "node:readline";
import { redactSecretText } from "../../shared/privacy/redaction";
import { daemonTransportLog } from "./transportLog";
import { prependNativeDependencyPath, resolvedFFmpegBinDirectory, whisperCPPCommandPath, whisperCPPBinDirectory } from "./nativeDependencies";
import { packagedDaemonPath, privatePythonRuntimeCommands, prependPathDirs, webTranslateHelperRuntime } from "./runtimeResources";
import { uiError } from "./uiError";

export type DaemonSession = {
  sessionId: string;
  baseUrl: string;
  token: string;
  pid: number;
  owned: boolean;
};

type ReadyJson = {
  schema_version: number;
  ready: boolean;
  base_url: string;
  token: string;
  pid: number;
};

type DaemonCommand = {
  command: string;
  argsPrefix: string[];
  cwd?: string;
  label: string;
};

function isReadyJson(value: unknown): value is ReadyJson {
  if (value === null || typeof value !== "object") {
    return false;
  }
  const record = value as Record<string, unknown>;
  return record.schema_version === 1 && record.ready === true && typeof record.base_url === "string" && typeof record.token === "string" && typeof record.pid === "number";
}

export class DaemonProcessManager {
  private child: ChildProcess | null = null;
  private session: DaemonSession | null = null;
  private starting: Promise<DaemonSession> | null = null;

  async ensureStarted(): Promise<DaemonSession> {
    if (this.session) {
      return this.session;
    }
    if (this.starting) {
      return this.starting;
    }
    const attached = this.attachedSession();
    if (attached) {
      daemonTransportLog("daemon.attach", { baseUrl: attached.baseUrl, owned: attached.owned });
      this.session = attached;
      return attached;
    }
    this.starting = this.startOwnedDaemon().finally(() => {
      this.starting = null;
    });
    return this.starting;
  }

  async repair(): Promise<DaemonSession> {
    await this.stop();
    this.session = null;
    return this.ensureStarted();
  }

  async stop(): Promise<void> {
    const pending = this.starting;
    if (this.child && !this.child.killed) {
      this.child.kill();
    }
    if (pending) {
      await pending.catch(() => undefined);
      if (this.child && !this.child.killed) {
        this.child.kill();
      }
    }
    const session = this.session;
    if (session?.owned && session.pid > 0 && process.platform === "win32") {
      await killWindowsProcessTree(session.pid).catch(() => undefined);
    }
    this.child = null;
    this.session = null;
  }

  private attachedSession(): DaemonSession | null {
    const baseUrl = process.env.FAST_SUB_DAEMON_BASE_URL;
    const token = process.env.FAST_SUB_DAEMON_TOKEN ?? "dev-token";
    if (!baseUrl) {
      return null;
    }
    return { sessionId: randomUUID(), baseUrl, token, pid: process.pid, owned: false };
  }

  private async startOwnedDaemon(): Promise<DaemonSession> {
    const daemon = resolveDaemonCommand();
    if (!daemon) {
      throw uiError("daemon_runtime_missing", "本地服务未找到", "没有找到 fast-sub-go，也无法定位开发环境 Go 入口。请先构建 Go daemon，或设置 FAST_SUB_GO 指向 fast-sub-go 可执行文件。", "打开诊断");
    }
    const args = [...daemon.argsPrefix, "serve", "--host", "127.0.0.1", "--port", "0", "--json-ready", "--max-running-jobs", "1"];
    daemonTransportLog("daemon.spawn", { command: daemon.label, cwd: daemon.cwd ?? process.cwd(), args: ["serve", "--host", "127.0.0.1", "--port", "0", "--json-ready", "--max-running-jobs", "1"] });
    const env = await scrubbedEnv();
    const child = spawn(daemon.command, args, {
      cwd: daemon.cwd,
      windowsHide: true,
      stdio: ["ignore", "pipe", "pipe"],
      env
    });
    this.child = child;
    const stderrTail: string[] = [];
    child.stderr?.setEncoding("utf8");
    child.stderr?.on("data", (chunk: string) => {
      stderrTail.push(redactSecretText(chunk));
      if (stderrTail.length > 20) {
        stderrTail.shift();
      }
    });
    return new Promise((resolvePromise, reject) => {
      let settled = false;
      const failStartup = (err: unknown) => {
        if (!settled) {
          settled = true;
          clearTimeout(timeout);
          if (this.child === child) {
            this.child = null;
            this.session = null;
          }
          reject(err);
        }
      };
      const timeout = setTimeout(() => {
        child.kill();
        failStartup(uiError("daemon_ready_timeout", "本地服务启动超时", stderrTail.join("\n") || "fast-sub-go 没有及时输出 ready JSON。"));
      }, 15000);
      if (!child.stdout) {
        child.kill();
        failStartup(uiError("daemon_ready_invalid", "本地服务握手无效", "fast-sub-go stdout 不可用。"));
        return;
      }
      const rl = createInterface({ input: child.stdout });
      child.once("error", (error) => {
        failStartup(uiError("daemon_exited_early", "本地服务启动失败", `${daemon.label}: ${error instanceof Error ? error.message : String(error)}`));
      });
      child.once("exit", (code) => {
        if (!settled) {
          failStartup(uiError("daemon_exited_early", "本地服务提前退出", `${daemon.label} exited with code ${code}. ${stderrTail.join("\n")}`));
          return;
        }
        if (this.child === child) {
          this.child = null;
          this.session = null;
        }
      });
      rl.once("line", (line) => {
        clearTimeout(timeout);
        try {
          const parsed = JSON.parse(line) as unknown;
          if (!isReadyJson(parsed)) {
            child.kill();
            failStartup(uiError("daemon_ready_invalid", "本地服务握手无效", "ready JSON schema 不符合预期。"));
            return;
          }
          const session: DaemonSession = {
            sessionId: randomUUID(),
            baseUrl: parsed.base_url,
            token: parsed.token,
            pid: parsed.pid,
            owned: true
          };
          settled = true;
          this.session = session;
          daemonTransportLog("daemon.ready", { baseUrl: session.baseUrl, pid: session.pid, owned: session.owned });
          resolvePromise(session);
        } catch (error) {
          child.kill();
          failStartup(uiError("daemon_ready_invalid", "本地服务握手无效", error instanceof Error ? error.message : String(error)));
        }
      });
    });
  }
}

async function killWindowsProcessTree(pid: number): Promise<void> {
  await new Promise<void>((resolve) => {
    execFile("taskkill.exe", ["/PID", String(pid), "/T", "/F"], { windowsHide: true, timeout: 10000 }, () => resolve());
  });
}

function resolveDaemonCommand(): DaemonCommand | null {
  const explicit = process.env.FAST_SUB_GO;
  if (explicit && existsSync(explicit)) {
    return { command: explicit, argsPrefix: [], label: explicit };
  }
  const packaged = packagedDaemonPath();
  if (packaged) {
    return { command: packaged, argsPrefix: [], cwd: app.getPath("userData"), label: packaged };
  }
  const repoRoot = resolve(process.cwd(), "..");
  const candidates = [
    join(process.cwd(), "fast-sub-go.exe"),
    join(process.cwd(), "fast-sub-go"),
    join(repoRoot, "fast-sub-go.exe"),
    join(repoRoot, "fast-sub-go"),
    join(app.getAppPath(), "..", "fast-sub-go.exe"),
    join(app.getAppPath(), "..", "fast-sub-go"),
    resolve(app.getAppPath(), "..", "..", "fast-sub-go.exe")
  ];
  const executable = candidates.find((candidate) => existsSync(candidate));
  if (executable) {
    return { command: executable, argsPrefix: [], label: executable };
  }
  const devMain = join(repoRoot, "cmd", "fast-sub-go");
  if (!app.isPackaged && existsSync(devMain)) {
    return { command: "go", argsPrefix: ["run", "./cmd/fast-sub-go"], cwd: repoRoot, label: "go run ./cmd/fast-sub-go" };
  }
  return null;
}

async function scrubbedEnv(): Promise<NodeJS.ProcessEnv> {
  const keep = ["PATH", "Path", "HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "SYSTEMROOT", "SystemRoot", "TEMP", "TMP", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "HOMEDRIVE", "HOMEPATH", "FAST_SUB_HOME", "FAST_SUB_MODEL_STORE_DIR", "FAST_SUB_CONFIG", "FAST_SUB_GO_CONFIG", "GOCACHE", "GOMODCACHE", "GOPATH"];
  const env: NodeJS.ProcessEnv = {};
  for (const key of keep) {
    if (process.env[key]) {
      env[key] = process.env[key];
    }
  }
  env.FAST_SUB_GO_CONFIG = env.FAST_SUB_GO_CONFIG ?? join(app.getPath("userData"), "fast-sub-go.toml");
  if (app.isPackaged) {
    env.FAST_SUB_PACKAGED_RUNTIME_ONLY = "1";
    const ffmpegBinDir = await resolvedFFmpegBinDirectory();
    if (ffmpegBinDir) {
      env.FAST_SUB_FFMPEG_BIN_DIR = ffmpegBinDir;
    }
    env.FAST_SUB_WHISPER_CPP_BIN_DIR = whisperCPPBinDirectory();
    const whisperCPPCommand = whisperCPPCommandPath();
    if (whisperCPPCommand) {
      env.FAST_SUB_WHISPER_CPP_COMMAND = whisperCPPCommand;
    }
  }
  const privatePython = privatePythonRuntimeCommands();
  if (privatePython.python) {
    env.FAST_SUB_PYTHON = env.FAST_SUB_PYTHON ?? privatePython.python;
  }
  if (privatePython.pythonCli) {
    env.FAST_SUB_PYTHON_CLI = env.FAST_SUB_PYTHON_CLI ?? privatePython.pythonCli;
  }
  if (privatePython.sttWorker) {
    env.FAST_SUB_STT_WORKER_COMMAND = env.FAST_SUB_STT_WORKER_COMMAND ?? privatePython.sttWorker;
  }
  const webHelper = webTranslateHelperRuntime();
  if (webHelper) {
    env.FAST_SUB_WEB_TRANSLATE_HELPER_COMMAND = env.FAST_SUB_WEB_TRANSLATE_HELPER_COMMAND ?? webHelper.command;
    env.FAST_SUB_WEB_TRANSLATE_HELPER_ARGS = env.FAST_SUB_WEB_TRANSLATE_HELPER_ARGS ?? JSON.stringify(webHelper.args);
    if (webHelper.electronRunAsNode) {
      env.ELECTRON_RUN_AS_NODE = env.ELECTRON_RUN_AS_NODE ?? "1";
    }
  }
  return prependNativeDependencyPath(prependPathDirs(env, privatePython.pathDirs));
}
