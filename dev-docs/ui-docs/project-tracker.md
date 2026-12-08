# Fast Sub 进度跟踪器

> 当前状态与任务索引入口。Round 11–15 历史流水日志已归档至 [`dev-docs/archive/history/ui-tracker-rounds-11-15.md`](../archive/history/ui-tracker-rounds-11-15.md)，默认不加载。

## 当前状态

- **活跃分支**：`feat/ui-v2-watch-studio`
- **发布基线**：`v0.13.2`（Windows x64 unsigned RC 与 macOS arm64 preview dmg 已完成 smoke 记录；Round 14 无 Key 网页翻译 JS helper 与 Round 15 本机依赖 detect-only/custom FFmpeg/bundled aria2 已合入 `master`）。
- **本轮已完成**：Unit **16.1 Mock-First Desktop UI v2**（3 步引导 + Capability Packs、主页 3 档处理模式、70/30 `WatchStudio` 原声 vs 配音对比台、单句重配、Layer 1/2 语境润色与 BYOK 强确认、MKV `-c:v copy` 导出弹窗、Model Store VRAM 适配与本地权重扫描），通过 `npm run typecheck`、`npm test`（104/104）及 `npm run build`。

## 活跃 Spec

- [`dev-docs/iterations/round16-v2-watch-studio-and-dubbing.md`](../iterations/round16-v2-watch-studio-and-dubbing.md)

## 待用户确认 / 下一步（未经授权不自动开工）

| Unit | 内容 | 状态 |
| --- | --- | --- |
| 16.1 | Mock-First Desktop UI v2（`WatchStudio`、Capability Packs、Context Polish UI） | Done（已推送 `feat/ui-v2-watch-studio`） |
| 16.2 | 安装包瘦身、`uv` 按需隔离配音运行时、Model Store 分片校验下载与硬链接复用 | Planned |
| 16.3 | Context 后处理后端（Layer 1 本地规则清理 + Layer 2 Ollama/BYOK 批处理） | Planned |
| 16.4 | 串行显存配音管线（`BSRoformer` / `IndexTTS-2.5` / `CosyVoice 3` / `Seed-VC`）与无损 MKV 封装 | Planned |

## 里程碑索引

| 阶段 | 主题 | 状态 | 参考文档 |
| --- | --- | --- | --- |
| Rounds 1–7.75 | Python v0 CLI、worker 架构与分层清理 | Done（归档） | [`archive/python-rounds/`](../archive/python-rounds/) |
| Rounds 8–10.5 | Go product core、CLI 与 local daemon REST/SSE API | Done | [`go-docs/specs/daemon-api.md`](../go-docs/specs/daemon-api.md) |
| Round 11 | Electron Mock-First Shell | Done（历史） | [`ui-docs/specs/round11-electron-mock-first-shell.md`](specs/round11-electron-mock-first-shell.md) |
| Round 12 | Electron 接入 Go Daemon（54/54 QA PASS） | Done（历史） | [`ui-docs/specs/round12-electron-daemon-integration.md`](specs/round12-electron-daemon-integration.md) |
| Round 13 | Windows x64 RC / macOS arm64 打包与发布准备 | Done（Windows）/ 跨机（macOS） | [`ui-docs/specs/round13-electron-productization-release.md`](specs/round13-electron-productization-release.md) |
| Round 14 | ASAR 外 JS Helper 无 Key 网页翻译恢复 | Done | [`iterations/round14-web-translation-js-helper.md`](../iterations/round14-web-translation-js-helper.md) |
| Round 15 | Detect-only 原生依赖、自定义 FFmpeg 目录与 bundled aria2 | Done | [`iterations/round15-native-dependency-readiness.md`](../iterations/round15-native-dependency-readiness.md) |
| **Round 16** | **Desktop UI v2（个人本地观影 / 跨语种配音工作台）** | **In Progress（16.1 Done）** | [`iterations/round16-v2-watch-studio-and-dubbing.md`](../iterations/round16-v2-watch-studio-and-dubbing.md) |

## 已知限制

- Windows 安装包未购买正式签名证书；macOS Developer ID 签名/公证与长任务退出 smoke 需在 macOS 机器完成。
- Round 16 目前仅完成 16.1 UI 与 mock 流程；Go daemon 配音任务、Model Store 8 线程分片下载及 `uv` 隔离配音 worker 尚未接入（由 16.2–16.4 承接）。

## 更新规则

- 本文件仅保留当前状态、活跃 Spec 链接与里程碑索引，控制在 ~100 行以内。
- 每完成一个独立 Unit 后更新此处状态与验证命令结果；详细流水排查记录写入对应 Round 的 spec 或归档至 `dev-docs/archive/history/`。
