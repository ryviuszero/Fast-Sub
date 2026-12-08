# Round 16: Fast Sub v2 个人本地观影与跨语种配音工作台

- **状态**：进行中（16.1 Done；16.2–16.4 Planned）
- **当前分支**：`feat/ui-v2-watch-studio`
- **产品定位**：面向个人本地观影（英语剧集、日语番剧）的 Drop-to-Run 桌面工作台，聚焦极简操作、本地/BYOK 语境字幕润色与保留原声情感/BGM 的跨语种配音。

## 设计与约束

1. **视觉与交互**：严格沿用 [`ui-context.md`](../ui-docs/ui-context.md) 与 `desktop/renderer/src/styles.css` 暖纸墨线体系（`#fbfaf6` / `#f3f0e8` / `#1f1d1a`），普通界面不暴露 daemon、SSE、job id、JSON 等技术词。
2. **隐私与 BYOK 边界**：音频/视频处理默认全部本地完成；Layer 1 语境清理纯离线执行；Layer 2 若启用 BYOK LLM 润色，必须在每次运行前弹窗确认「仅上传字幕文本、不上传音视频」，raw API key 仅保留在 Electron `safeStorage` + daemon 内存一次性 `secret_ref`。
3. **体积与显存策略**：核心安装包保持精简，重型配音模型与 Python AI 依赖通过按需 `uv` 隔离环境加载；后端管线采用串行显存释放（分离 → 转写 → 润色 → 配音克隆），避免 OOM。
4. **契约兼容**：保持现有 Python CLI、`FastSubClient` 与 Go daemon REST/SSE 公共接口向后兼容。

## 工作单元拆解

### Unit 16.1：Mock-First Desktop UI v2（Done）
- **交付内容**：
  - 扩展 `desktop/shared/contracts/types.ts`、`MockFastSubClient` 与 `desktop/renderer/src/app/packs.ts`。
  - 升级 [`setup.tsx`](../../desktop/renderer/src/app/screens/setup.tsx)（3 步引导、GPU 识别、3 套 Capability Packs）与 [`main.tsx`](../../desktop/renderer/src/app/screens/main.tsx)（3 档处理模式与样例直达）。
  - 新增 [`WatchStudio`](../../desktop/renderer/src/app/screens/studio.tsx)（日漫 JA / 美剧 EN 双样例、A/B 三音轨盲听对比、台词编辑与单句重配、角色音色面板、Layer 1/2 语境润色 + BYOK 强确认、MKV `-c:v copy` 无损导出弹窗）。
  - 升级 [`SettingsModels`](../../desktop/renderer/src/app/screens/settings.tsx)（显存适配标签、能力包/单模型过滤、本地权重扫描提示、分离与克隆模型展示）与完整双语 i18n。
- **验收**：`cd desktop && npm run typecheck && npm test && npm run build` 全部通过（104/104 tests）。

### Unit 16.2：安装包瘦身、`uv` 按需隔离运行时与 Model Store 增强（Planned）
- **目标边界**：Electron 安装包 + Go Daemon + `whisper.cpp` 与按需 `uv` 配音环境管理；Go 模型下载器升级为 8 线程分片 + SHA-256 校验 + HF/ModelScope 自动切换；暴露显卡 VRAM 探测接口与本地已有 HF/Whisper 权重目录硬链接扫描复用。
- **验收**：Go 单元测试覆盖分片断点校验、镜像 fallback 与目录扫描边界；Electron 打包体积显著低于内置完整 Python AI 环境。

### Unit 16.3：双层 Context 字幕后处理后端（Planned）
- **目标边界**：
  - Layer 1 本地规则引擎（禁止转写前盲目全局降噪、Scene+VAD 静音裁切、异常语速/无声幻觉过滤、日语助词断句与起句时间微调）。
  - Layer 2 `Ollama` 本地与 BYOK OpenAI-compatible 语境批次翻译/润色（口吻预设、术语表、配音时长字符约束）。
- **验收**：Python/Go 单测覆盖本地规则幂等性、术语表注入及 BYOK 请求脱敏；无真实网络依赖下测试全绿。

### Unit 16.4：串行显存配音管线与无损 MKV 封装（Planned）
- **目标边界**：Go daemon 编排串行 worker（`BSRoformer` 人声/BGM 分离 → ASR → 后处理 → `IndexTTS-2.5` / `Fun-CosyVoice 3.0` / `Seed-VC` 音色克隆），支持前端 `WatchStudio` 单句重配接口与 `ffmpeg -c:v copy` 多音轨 MKV 无损封装，移除静态样例依赖并接入 `DaemonFastSubClient`。
- **验收**：Go job orchestration 集成 fake worker 单测、Electron `DaemonFastSubClient` contract 测试与端到端取消/显存清理 smoke。
