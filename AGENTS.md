# Fast Sub Agent 指南

## 启动上下文

从 [`dev-docs/ui-docs/project-tracker.md`](dev-docs/ui-docs/project-tracker.md) 开始。若其“活跃 Spec”列出了文档，继续阅读该 Spec；否则遵循当前状态说明，不自动挑选 backlog 或启动下一大功能。

按需按任务路由加载，不默认全量阅读历史归档：

| 当前任务 | 仅补充阅读 |
| --- | --- |
| 产品范围 / 用户流程 | [`dev-docs/ui-docs/project-overview.md`](dev-docs/ui-docs/project-overview.md) |
| UI 颜色、排版与组件 Token | [`dev-docs/ui-docs/ui-context.md`](dev-docs/ui-docs/ui-context.md) |
| Electron 边界、IPC 与安全存储 | [`dev-docs/ui-docs/architecture.md`](dev-docs/ui-docs/architecture.md) |
| Go Daemon REST / SSE 契约 | [`dev-docs/go-docs/specs/daemon-api.md`](dev-docs/go-docs/specs/daemon-api.md) |
| 代码规范 / AI 协作规则 | [`dev-docs/ui-docs/code-standards.md`](dev-docs/ui-docs/code-standards.md)、[`dev-docs/ui-docs/ai-workflow-rules.md`](dev-docs/ui-docs/ai-workflow-rules.md)、[`dev-docs/go-docs/project-standards.md`](dev-docs/go-docs/project-standards.md) |
| 对外版本快照与发布检查 | [`dev-docs/current-status.md`](dev-docs/current-status.md)、[`dev-docs/release/validation.md`](dev-docs/release/validation.md) |
| 历史轮次与已归档日志 | [`dev-docs/archive/`](dev-docs/archive/)（默认不加载，仅排查历史原因时按需检索） |

## 架构边界与硬约束

```text
desktop/ (Electron + React + Vite)
   └── FastSubClient (MockFastSubClient | DaemonFastSubClient via preload IPC)
         └── cmd/fast-sub-go + internal/ (Go core & daemon on 127.0.0.1 + ready token)
               ├── native: ffmpeg / ffprobe / whisper.cpp
               └── isolated Python workers: src/fast_sub & src/fast_sub_workers
```

- **默认本地隐私**：任何向远程 API 或网页 provider 发送音频或字幕文本的操作均不得隐式发生，必须先在 UI 明确确认上传内容。
- **凭据与脱敏**：renderer 绝不接触 Node.js、shell、daemon ready token 或 raw API key（仅由 Electron `safeStorage` + daemon 内存 `secret_ref` 处理）；日志与错误必须脱敏，不得提交真实媒体、模型权重或秘密信息。
- **契约兼容**：未经明确授权，保持现有 Python CLI、退出码、JSON stdout 纯净性、`FastSubClient` 与 Go daemon REST/SSE 公共接口向后兼容。
- **技术词隔离**：不在普通用户主界面文案暴露 `daemon`、`worker`、`SSE`、`job id`、`JSON` 等内部术语（仅限诊断页）。
- **测试边界**：默认自动化测试使用 mock/fake，不访问真实网络、真实 OpenAI、真实大模型或 GPU。
- **上下文整洁**：保持本文件与 `project-tracker.md` 精简（各约 100 行以内）；完成的轮次细节归档至 `dev-docs/archive/history/`。

## 标准验证命令

- **Go**：`go test ./...`
- **Python**：`uv run ruff format --check src/fast_sub tests && uv run ruff check src/fast_sub tests && uv run mypy src && uv run pytest`
- **Desktop**：`cd desktop && npm run typecheck && npm test && npm run build`
