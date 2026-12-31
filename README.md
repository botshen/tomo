<p align="center">
  <img src="app/assets/icon.png" width="96" height="96" alt="Tomo logo" />
</p>

<h1 align="center">Tomo</h1>

<p align="center">
  <strong>把你电脑里的所有 AI 装进一个原生群聊 —— 设个总管，赋予灵魂，一起干活。</strong><br />
  Turn Codex, Claude Code, Pi, Antigravity, Ollama, and OpenAI-compatible models into a native group chat.
</p>

---

## Highlights / 核心特性

- **原生 IM 群聊体验（中英双语）**：单聊与多人群聊统一在干净的三栏原生界面中，内置简体中文 / English 一键切换。
- **开箱复用本机订阅 + OpenAI 兼容流式**：自动探测本机已登录的 **Codex CLI / Claude Code / Pi / Antigravity / Ollama**，并支持在设置弹窗中随时添加任意 **OpenAI 兼容 API**（仅保存于本机 `~/.tomo/config.json`，零隐私上传）。
- **总管 + 自由灵魂 + 并发 `@所有人`**：无硬编码角色，任意成员可一键设为「总管」或编写自定义「灵魂」，`@所有人` 并发流式吐字并实时展示生成速率（`tok/s`）。
- **双进程极简架构**：
  - `core/`（`tomod`）：纯 Go 标准库零依赖守护进程，负责 CLI 探测、多引擎流式调度、并行群聊路由与本地存储。
  - `app/`：100% 纯 TSX + Tailwind 的 [Native Shell (NSH v0.12)](https://nsh.dev) 客户端，毫秒级热构建、跨 macOS / Windows / Linux / iOS / Android / Web 原生渲染。

## Quick Start / 快速运行

```sh
# 1. Install Go 1.24+ and NSH CLI v0.12+
curl -fsSL https://nsh.dev/install.sh | sh

# 2. Launch tomod (Go daemon) + native Tomo desktop client
./scripts/dev.sh
```

Run checks & tests:
```sh
cd core && go vet ./... && go test ./...
cd app && nsh check . && nsh test App.test.tsx
```

## License

Apache-2.0
