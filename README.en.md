<div align="center">

# Agent Notify

<!-- codex-github-rules:bilingual-summary -->
> **中文简介**：AI 编码代理通知工具，支持 Codex 飞书用量心跳和跨平台钩子

> **English summary**: AI coding agent notifications with Codex Feishu usage heartbeat and cross-platform hooks

> **Fork 说明 / Fork note**：这是上游项目的公开 fork；下方保留并延续上游文档。

---

<p align="center"><b>Notifies you when your agent needs you</b>

[![Go Version](https://img.shields.io/badge/Go-%3E%3D1.25-blue.svg)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Release](https://img.shields.io/github/v/release/CHENJIAMIAN/agent-notify.svg)](https://github.com/CHENJIAMIAN/agent-notify/releases)

<p align="center"><a href="README.md">简体中文</a> | <b>English</b></p>

</div>

## Overview

Agent Notify hooks into the lifecycle events of AI coding agents (Claude Code, Codex, ZCode, Grok, etc.) and pushes them to your phone and desktop. Get notified the moment your agent needs permission, is waiting for input, finishes a task, or fails — so you never have to babysit a running agent.

Supported delivery channels: **OS-native system notifications**, **Feishu/Lark**, **WeChat Work (企业微信)**, **DingTalk (钉钉)**, **Bark (iOS)**, and **ntfy**.

<p align="center">
  <img src="assist/demo.gif" alt="Agent Notify demo" width="700">
</p>

## Quick Start

```bash
npx agent-notify
```



## Features

### Supported Channels

| Channel | Description | Setup   |
|:--------|------|---------|
| 🖥️ System Notification | Native notifications on macOS, Linux, and Windows | Default |
| <img src="assist/logo/feishu.png" width="24" align="absmiddle"> Feishu / Lark | One-click QR-code binding; push via Feishu bot messages | QR scan |
| <img src="assist/logo/qiyeweixin.png" width="24" align="absmiddle"> WeChat Work | Push notifications via a WeChat Work group bot webhook | Webhook |
| <img src="assist/logo/dingding.png" width="24" align="absmiddle"> DingTalk | Push notifications via a DingTalk group bot webhook | Webhook |
| <img src="assist/logo/bark.png" width="24" align="absmiddle"> Bark | Push to iOS devices via a Bark webhook URL | Webhook |
| <img src="assist/logo/ntfy.png" width="24" align="absmiddle"> ntfy | Push via ntfy.sh or self-hosted ntfy server | Topic |
| <img src="assist/logo/slack.png" width="24" align="absmiddle"> Slack | Push via Slack Incoming Webhook | Webhook |
| <img src="assist/logo/discord.png" width="24" align="absmiddle"> Discord | Push via Discord channel webhook | 🚧 Webhook |
| <img src="assist/logo/telegram.png" width="24" align="absmiddle"> Telegram | Push via Telegram Bot API | 🚧 Bot token |

### Supported Events

| Event | Description | Claude Code | Codex | ZCode | Grok |
|------|------|:---:|:---:|:---:|:----:|
| `permission_required` | Agent needs authorization (e.g. to run a command) | ✅ | — | ✅ |  ✅  |
| `input_required` | Agent is waiting for user input | ✅ | — | — |  ✅  |
| `run_completed` | Task finished | ✅ | ✅ | ✅ |  ✅  |
| `run_failed` | Task failed | ✅ | — | ✅ |  ✅  |

Notes:

- Claude Code subscribes via hooks in `~/.claude/settings.json`: `PermissionRequest`, `Notification`, `Stop`, `PostToolUseFailure`, and `SessionStart`.
- This fork subscribes Codex via `~/.codex/hooks.json` to `UserPromptSubmit` and `Stop`. `UserPromptSubmit` only records the beginning of a turn so long-running tasks can report progress; `Stop` is mapped to `run_completed`. It intentionally avoids intermediate tool and permission notifications.
- ZCode subscribes via `~/.zcode/cli/config.json`: `SessionStart`, `PermissionRequest`, `PostToolUseFailure`, and `Stop`, mapped to `permission_required`, `run_failed`, and `run_completed`. ZCode has no `Notification` event (so no `input_required`), and its hook schema is strict — an unknown event name will cause the whole hooks config to be silently dropped.
- Grok subscribes via `~/.grok/hooks/agent-notify.json`: `SessionStart`, `Notification`, `Stop`, `StopFailure`, and `PostToolUseFailure`. There is no dedicated `PermissionRequest` event; `Notification`s with permission/approval semantics map to `permission_required` (marked *), others map to `input_required`. `StopFailure` / `PostToolUseFailure` map to `run_failed`.
- **`SessionStart` does not produce a notification.** It is subscribed on every agent solely to capture the terminal window at session start, which powers Linux window-level [Click-to-Focus](#click-to-focus). On macOS/Windows the SessionStart hook is a no-op.

### Supported Platforms

| Platform | Architecture | Status |
|:---:|:---:|:---:|
| macOS | amd64 / arm64 | ✅ |
| Linux | amd64 / arm64 | ✅ |
| Windows | amd64 / arm64 | ✅ |

### Click-to-Focus

System notifications are clickable — clicking one brings you back to the terminal / window where the agent is running. Behavior differs by platform:

- **macOS** — App-level by default (activates the agent's terminal/IDE app). For window-level focus (return to the exact window even when several are open), set `AGENT_NOTIFY_FOCUS_PRECISION=window` in your login shell environment (e.g. `~/.zshrc`); this uses a bundled helper and requires Accessibility permission. Unset stays app-level.
- **Linux (X11)** — Window-level. The exact terminal window is captured at session start (via the `SessionStart` hook) and re-focused on click, so it distinguishes sibling windows of single-process terminals (deepin-terminal, GNOME Terminal, etc.). Native Wayland windows can't be targeted.
- **Windows** — Returns to the terminal window via a bundled helper.

> **`AGENT_NOTIFY_FOCUS_PRECISION`** accepts `window` (window-level) or `app` (app-level — the default). Values are case-insensitive and whitespace-trimmed; anything unset or unrecognized falls back to `app`. This variable **only affects macOS** — Linux is always window-level, and Windows uses its own helper.

Click-to-focus is enabled by default for the System channel; the target app/window is detected automatically from the hook's environment and process tree.




## Configuration

On first run, the launcher downloads the platform-specific binary matching the current npm package version from GitHub Releases and installs it to:

- macOS / Linux: `~/.agent-notify/agent-notify`
- Windows: `~/.agent-notify/agent-notify.exe`

On every subsequent run it checks the local binary version: it downloads if missing, updates if outdated, and otherwise runs directly. The launcher never persistently modifies `PATH` — it always executes via an absolute path.

> **Note**: Codex integrates through the official hooks system in `~/.codex/hooks.json` and subscribes to `UserPromptSubmit` plus `Stop`. After first install, run `/hooks` inside Codex to complete the trust review.
>
> **Grok**: Writes `~/.grok/hooks/agent-notify.json`. Global hooks are always trusted; project hooks (`.grok/hooks/`) require `/hooks-trust` or `--trust`. After install, run `/hooks` (or `Ctrl+L`) inside Grok to confirm they loaded.


> You don't need to edit config files by hand — this section is for reference only.

Agent Notify's own config lives at `~/.agent-notify/config.yaml`. **New installs start with all agents and channels disabled** — run `npx agent-notify` (setup wizard) once to enable the agents and channels you want. This avoids showing unconfigured agents as ready in view/doctor after a partial setup. Existing config files are left unchanged.

Agent integration config locations:

- Claude Code: `~/.claude/settings.json` (writes hooks → command `agent-notify handle-claude-hook`)
- Codex: `~/.codex/hooks.json` (writes hooks → command `agent-notify handle-codex-hook`; run `/hooks` inside Codex to complete trust)
- ZCode: `~/.zcode/cli/config.json` (writes `hooks.events.<Event>` + `hooks.enabled` → command `agent-notify handle-zcode-hook`; restart ZCode for the config to take effect)
- Grok: `~/.grok/hooks/agent-notify.json` (writes hooks → command `agent-notify handle-grok-hook`; project scope uses `.grok/hooks/agent-notify.json`)

### Codex Feishu Usage Heartbeat

This fork adds a `usage-heartbeat` command for Codex + Feishu. Run it from an OS scheduler (for example, once per minute). For an active Codex turn, it sends a progress update every 10 minutes until the `Stop` hook arrives. When no turn is active, it sends a usage message only when at least one JSONL session file under `~/.codex/sessions` is readable and every such file has a last-modified time outside the 30-minute window. An unreadable directory, no session files, or any recently modified file suppresses the message. Ordinary Feishu notifications do not affect this decision; the previous usage heartbeat is used only as a 30-minute delivery cooldown. Quiet hours apply only to usage messages.

```bash
agent-notify usage-heartbeat --dry-run
```

The command records each successful heartbeat for its own cooldown, so repeated scheduler checks do not create extra messages. It requires both Codex notifications and the Feishu channel to be enabled.

### WeChat Work Bot Binding Tip

1. **Create a single-person notification group**: start a group chat in WeChat Work (pull in a few colleagues). After it's created, **do not post anything**, then remove the others — the group becomes your personal notification channel.
2. **Add a bot**: "Group Settings" → "Message Push" → "Add" → "Custom Message Push", name it and save.
3. **Get the webhook URL**: copy the generated URL, which looks like `https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=xxx`.
4. **Bind it**: run `npx agent-notify`, enable the WeChat Work channel in the setup wizard, and paste the webhook URL.
> Older WeChat Work versions: "Group Settings" → "Group Bots" → "Add Bot" → "New Bot", name it and save.


<p align="center">
  <img src="assist/workflow.png" alt="Workflow diagram" />
</p>

## Screenshots

| | |
|:---:|:---:|
| <img src="assist/launch-setting.png" alt="Setup" width="75%"> | <img src="assist/feishu-bind.png" alt="Feishu binding" width="75%"> |
| **Setup** | **Feishu Binding** |
| <img src="assist/feishu-notify-phone.png" alt="Feishu notification" width="55%"> | <img src="assist/wecom-notify.jpg" alt="WeChat Work notification" width="55%"> |
| **Feishu Notification** | **WeChat Work Notification** |
| <img src="assist/system-notify.png" alt="System notification" width="55%"> | |
| **System Notification** | |


## Acknowledgments

Thanks for the support and feedback from the friends at [LINUX DO](https://linux.do/).

<!-- fork-disclosure: CHENJIAMIAN -->
## Fork-specific Changes / Fork 专属改动

- **Upstream / 上游**: [hellolib/agent-notify](https://github.com/hellolib/agent-notify)
- **What changed / 具体改动**:
  - 中文：基于 Codex + 飞书的增强：新增 Codex 事件与 JSONL 转录解析、异步通知队列，以及默认每 30 分钟的使用率心跳。
  - 中文：活动 Codex 轮次会每 10 分钟推送一次进度，直到 `Stop`；空闲使用率消息仅在所有 Codex 会话 JSONL 文件 30 分钟内均未更新时发送，01:00-08:00 静默时段只抑制该消息；同时增加通知去重和乱序时间保护。
  - 中文：Windows hook 后台运行不再弹控制台窗口；飞书通知改为纯文本消息。
  - English: Codex + Feishu enhancements: adds Codex event and JSONL transcript parsing, an asynchronous notification queue, and a default 30-minute usage heartbeat.
  - English: Active Codex turns receive progress updates every 10 minutes until `Stop`; idle usage messages are sent only after every Codex session JSONL file has been unchanged for 30 minutes, and 01:00-08:00 quiet hours suppress only those messages; notification deduplication and out-of-order timestamp protection are included.
  - English: Windows hooks run without a visible console window, and Feishu notifications use plain text.
- **Evidence / 依据**: [`c3c9bdd`](https://github.com/CHENJIAMIAN/agent-notify/commit/c3c9bdd9da4a3bc569c847a82c9f4b93d885d45e), [`238c2a1`](https://github.com/CHENJIAMIAN/agent-notify/commit/238c2a146c6d4187d2746c041ec2551685a54bfe), [`d1c1977`](https://github.com/CHENJIAMIAN/agent-notify/commit/d1c19771f28bdb9cf6f8098e0873530e395b998d)
- **Scope / 范围**: These are fork-maintained changes and are not represented as upstream releases. / 这些改动由本 fork 维护，不应视为上游正式发布版本。
