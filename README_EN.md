<h1 align="center">
  <a href="https://www.kikoteam.com/en/"><img src="web/public/brand/mark.svg" alt="KIKO" height="44" valign="middle" /></a>&nbsp; KIKO · KikoTeam
</h1>

<p align="center">
  <a href="https://github.com/unrealm-ai/kikoteam/stargazers"><img src="https://img.shields.io/github/stars/unrealm-ai/kikoteam?style=flat&amp;label=%E2%98%85&amp;color=159F73" alt="GitHub Stars" /></a>
  <a href="https://github.com/unrealm-ai/kikoteam/actions/workflows/images.yml"><img src="https://img.shields.io/github/actions/workflow/status/unrealm-ai/kikoteam/images.yml?style=flat&amp;label=images&amp;logo=githubactions&amp;logoColor=white" alt="Container Images CI" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache_2.0_with_Conditions-159F73?style=flat" alt="License: Apache 2.0 with Conditions" /></a>
  <a href="backend/go.mod"><img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&amp;logo=go&amp;logoColor=white" alt="Go 1.26+" /></a>
  <a href="web/package.json"><img src="https://img.shields.io/badge/Vue-3.5-4FC08D?style=flat&amp;logo=vuedotjs&amp;logoColor=white" alt="Vue 3.5" /></a>
  <img src="https://img.shields.io/badge/macOS%20%7C%20Linux%20%7C%20Docker-24292F?style=flat" alt="Supported platforms: macOS, Linux, Docker" />
</p>

<p align="center">
  <sub><a href="README.md">简体中文</a> · <b>English</b></sub>
</p>

<h2 align="center">Turn team roles into AI employees.</h2>

<p align="center">
  Open source and self-hostable. Bring your existing Codex subscription or any LLM API, pair it with versioned Skills and business MCP tools, and put dedicated AI teammates right inside Web, Feishu (Lark), DingTalk, and WeCom. Delegate in chat—tasks run in parallel, report back when done, and pause for your approval before high-risk actions.
</p>

<h3 align="center">
  <a href="https://www.kikoteam.com/en/"><ins>Try KIKO Cloud</ins></a> &nbsp;·&nbsp;
  <a href="#quick-start"><ins>Self-Host Locally</ins></a> &nbsp;·&nbsp;
  <a href="https://www.kikoteam.com/en/templates/"><ins>Explore Templates →</ins></a>
</h3>

<p align="center">
  <img src="docs/assets/readme/preview-carousel.gif" alt="KIKO UI preview: parallel chat and background tasks, AI employee marketplace, enterprise IM channels, and admin console" width="960" />
</p>

## Features

<table>
<tr>
<td width="50%" valign="middle">

### Chat While Tasks Run in Parallel

Keep talking in the foreground while file analysis, research, and multi-step tool calls spin off into parallel background tasks. Steer or queue extra instructions mid-run, stop anytime, or replay full execution traces.

[Core Concepts](https://www.kikoteam.com/en/docs/core-concepts/) · [Quickstart →](https://www.kikoteam.com/en/docs/quickstart/)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/en/docs/core-concepts/"><img src="docs/assets/readme/chat-tasks.png" alt="Foreground chat running alongside 11 parallel background tasks" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### Approve Before Acting, Respect Guardrails

At critical checkpoints, AI employees pause and ask designated owners for confirmation. Even when investigating two urgent customer escalations (`ORD-1042` and `ORD-1087`) in parallel with full reports and draft replies, they **only read data—never mutating orders or messaging customers** until you approve, then resume from the exact same context.

[Approvals & Handoffs](https://www.kikoteam.com/en/docs/human-in-the-loop/) · [Collaboration Guide →](docs/guides/channels-and-collaboration.md)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/en/docs/human-in-the-loop/"><img src="docs/assets/readme/case-parallel-orders.png" alt="Parallel investigation report and draft reply for urgent ticket ORD-1087 awaiting human approval" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### Native Feishu, DingTalk & WeCom Channels

Connect through outbound long-lived links—Feishu WebSocket, DingTalk Stream, and WeCom bots—with **no public inbound ports required**. Supports DMs, group `@` mentions, org directory sync, and controlled cross-group context sharing, delivering results straight to target project groups.

[IM Channels](https://www.kikoteam.com/en/docs/im-channels/) · [Automation Triggers →](https://www.kikoteam.com/en/docs/automation-triggers/)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/en/docs/im-channels/"><img src="docs/assets/readme/im-channels.png" alt="Feishu, WeCom, and DingTalk outbound long-lived channel setup, directory sync, and group policies" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### AI Employee Marketplace & Role Templates

Start with 7 built-in open-source role templates and 3 interactive sample sandboxes, filterable by industry, category, and tags. Clone any template into an independent employee copy in one click, build roles conversationally with *KIKO Assistant*, or publish team configurations as reusable workspace templates.

[Browse Templates](https://www.kikoteam.com/en/templates/) · [Docs →](https://www.kikoteam.com/en/docs/employee-market/)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/en/templates/"><img src="docs/assets/readme/market.png" alt="AI Employee Marketplace with interactive sample sandboxes and industry, category, and tag filters" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### Shared Project Workspace & Real Deliverables

Every conversation ships with a persistent project directory. Drop in spreadsheets, docs, or media assets and let AI employees run scripts, generate posters, build decks, or render promo videos—all saved in place for instant preview and original file download.

[Platform Overview](https://www.kikoteam.com/en/docs/overview/) · [5-Minute Quickstart →](docs/getting-started.md)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/en/docs/overview/"><img src="docs/assets/readme/task-artifacts.png" alt="Brand poster and design spec deliverables previewed and ready to download in the task artifact panel" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### Versioned Skill Library

Package team SOPs into immutable, versioned Skills so AI employees deliver consistently. Includes 12 ready-to-use official Skills (weekly rollups, Excel merge & audit, ledger reconciliation, slide decks, PR review, video editing, and more), plus custom imports via ZIP, GitHub, or Markdown.

[Skills & MCP Guide](https://www.kikoteam.com/en/docs/skills-and-mcp/) · [Full Guide →](docs/guides/employees-and-capabilities.md)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/en/docs/skills-and-mcp/"><img src="docs/assets/readme/skills.png" alt="Official Skill library with 12 ready-to-use enterprise SOP workflow packages" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### MCP Business Plugin Ecosystem

Connect directly to live systems instead of copying and pasting. Ships with a built-in official MCP catalog (Feishu Cloud Docs, GitHub, Tencent Meeting Notes, DingTalk To-Do, Fxiaoke CRM, web search, Amap, A-share market data, and managed text-to-image / text-to-video), plus any remote HTTP MCP server (no auth / API key / Bearer / OAuth).

[Plugin Docs](https://www.kikoteam.com/en/docs/skills-and-mcp/) · [Full Guide →](docs/guides/employees-and-capabilities.md)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/en/docs/skills-and-mcp/"><img src="docs/assets/readme/plugins.png" alt="Official MCP plugin catalog including Feishu Docs, GitHub, CRM, market data, and web search" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### Per-Surface Capability Authorization

Bundle Skills and MCP tools into versioned capability packages and scope each one independently across **DM / Group Chat / Trigger** surfaces. Permissions and account state are re-verified before every turn, and manual package upgrades never disrupt in-flight tasks.

[Security & Governance](https://www.kikoteam.com/en/docs/security-governance/) · [Security Policy →](SECURITY.md)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/en/docs/security-governance/"><img src="docs/assets/readme/case-capability-packages.png" alt="Per-surface capability package authorization scoped across DM, group chat, and trigger surfaces" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### Enterprise Admin & Multi-Model Governance

Manage platform accounts, multi-protocol model pools, managed model proxies, credit billing, and member/department access boundaries in one console. Model keys and plugin credentials are encrypted at rest and never echoed by APIs.

[Deployment Guide](docs/deployment.md) · [Online Docs →](https://www.kikoteam.com/en/docs/self-hosted-deployment/)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/en/docs/self-hosted-deployment/"><img src="docs/assets/readme/admin-console.png" alt="Enterprise admin console managing platform accounts, managed models, credit billing, and global policies" width="100%" /></a>
</td>
</tr>
</table>

**Also in the box:**

- **[Bring Your Existing Codex Subscription](#quick-start)**: Automatically detects a signed-in local Codex CLI on first local run to bind KIKO Assistant upon your confirmation—or connect your own OpenAI, Anthropic, or DeepSeek API keys.
- **[Cron Schedules & Webhook Triggers](https://www.kikoteam.com/en/docs/automation-triggers/)**: Built-in Cron checks, fixed reminders, and GitHub / signed generic Webhooks with strict idempotency so employees react 24/7.
- **[Multi-Employee Handoffs & Item Board](https://www.kikoteam.com/en/docs/human-in-the-loop/)**: Hand off complex work across AI employees for review and acceptance, tracked end-to-end on a three-column work-item board and TaskSpace.
- **[Built-in File & Managed Bash Sandbox](sandbox-runner/builtin-mcp/README.md)**: 11 built-in file and managed Bash tools (`read` / `write` / `edit` / `grep` / `find` / `ls` and `bash_*` with PTY support), supporting both default `process` mode and rootless `podman` container isolation ([Execution Modes](sandbox-runner/docs/execution-modes.md)).
- **[Full Trace Replay & Audit Trail](docs/guides/channels-and-collaboration.md)**: Inspect every tool call, task transition, authorization snapshot, and foreground report for debugging and auditing.
- **[Same Stack, Cloud or Private](https://www.kikoteam.com/en/docs/overview/)**: Launch instantly on [kikoteam.com](https://www.kikoteam.com/en/) or self-host the complete open-source repository inside your private network with full data residency.
- **[On the Roadmap](docs/README.md#功能状态)**: Local stdio plugin process hosting and group-chat image & voice understanding.

<details>
<summary>🎬 Expand end-to-end interactive walkthrough &amp; chat-while-working workbench</summary>

<p align="center">
  <img src="docs/assets/demo-overview.gif" alt="KIKO end-to-end workflow preview: pick a template, delegate tasks, run parallel background work while chatting, and download deliverable reports" width="960" />
  <br /><sub><b>End-to-End Interactive Demo</b> (Pick template → Delegate task → Chat while running → Download report)</sub>
</p>

<p align="center">
  <img src="docs/assets/readme/chat-workbench.png" alt="Chat-while-working workbench invoking video generation alongside the shared project file tree" width="960" />
  <br /><sub><b>Chat-While-Working Workbench</b> (Iterate in foreground chat while rendering video assets directly into the shared project folder)</sub>
</p>

</details>

---

## Supported Models, Channels & Ecosystem

Works with major LLM protocols, your existing local Codex subscription, enterprise IM platforms, and remote MCP tools—**if it speaks OpenAI, Anthropic, or HTTP MCP, it runs in KIKO**.

**Models & Execution Runtimes**

<p>
  <kbd>Codex (Local Subscription &amp; API)</kbd> &nbsp;
  <kbd>OpenAI Responses</kbd> &nbsp;
  <kbd>OpenAI Chat Completions</kbd> &nbsp;
  <kbd>Anthropic Messages (Claude)</kbd> &nbsp;
  <kbd>DeepSeek</kbd> &nbsp;
  <kbd>Pi Runtime</kbd> &nbsp;
  <kbd>+ any compatible gateway</kbd>
</p>

**Workplace IM & Triggers**

<p>
  <kbd>Web Workbench</kbd> &nbsp;
  <kbd>Feishu / Lark (WebSocket)</kbd> &nbsp;
  <kbd>DingTalk (Stream)</kbd> &nbsp;
  <kbd>WeCom Bot</kbd> &nbsp;
  <kbd>Cron Schedules</kbd> &nbsp;
  <kbd>GitHub Webhook</kbd> &nbsp;
  <kbd>Signed Generic Webhook</kbd>
</p>

**Built-in MCP Plugins & Skills**

<p>
  <kbd>GitHub</kbd> &nbsp;
  <kbd>Feishu Cloud Docs</kbd> &nbsp;
  <kbd>DingTalk To-Do</kbd> &nbsp;
  <kbd>Tencent Meeting Notes</kbd> &nbsp;
  <kbd>Fxiaoke CRM</kbd> &nbsp;
  <kbd>WeChat Official Drafts</kbd> &nbsp;
  <kbd>Tavily</kbd> &nbsp;
  <kbd>Exa</kbd> &nbsp;
  <kbd>Zhipu Search</kbd> &nbsp;
  <kbd>Amap</kbd> &nbsp;
  <kbd>A-Share Market Data</kbd> &nbsp;
  <kbd>Image &amp; Video Gen</kbd> &nbsp;
  <kbd>12 Official SOP Skills</kbd> &nbsp;
  <kbd>+ any remote HTTP MCP</kbd>
</p>

---

## Quick Start

### Hosted Cloud — Zero Setup

- **[Open kikoteam.com](https://www.kikoteam.com/en/)** — Launch directly in your browser with 3 interactive sample sandboxes, curated role templates, and isolated workspace data.

### Self-Hosted — macOS & Linux

Ensure **Docker Engine + Docker Compose v2** is installed and port `18080` is free (no need to install Go, Node.js, Python, or PostgreSQL on the host; if Docker is missing, `./start.sh` guides you through official installation):

```bash
git clone https://github.com/unrealm-ai/kikoteam.git
cd kikoteam
./start.sh
```

On the first run, `./start.sh` initializes `.env` and random secrets, starts the services, migrates the database, and syncs the official catalog. Only on a loopback deployment with no accounts does it create the `kiko` administrator and first workspace, open the browser, and sign in automatically. If no browser opens, visit **`http://localhost:18080`** and sign in as `kiko@localhost` with the initial password `kikoadmin`. That initial password is for local deployments only.

If local Codex is signed in and available, the workbench asks whether KIKO Assistant should use it. Confirming adds the model to the workspace and binds it to the assistant; declining adds nothing. You can also add and test a model under **Resources → Models**, then create an employee in the **AI Employee Market**. If the database already has an account, `./start.sh` does not create an account, sign in automatically, or discover local Codex.

<details>
<summary>Common management commands (<code>./start.sh</code>)</summary>

| Command | Description |
| --- | --- |
| `./start.sh` / `./start.sh up` | Build and start using the local repository |
| `./start.sh --update` | Fast-forward pull upstream changes on the current branch, then rebuild and start |
| `./start.sh status` | Show container status and health checks |
| `./start.sh logs` | Show this project’s container exit codes, OOM state, restart counts, current error categories, recent stop events, and service logs |
| `./start.sh down` | Stop containers (preserves database volume and `~/.kiko` workspace directory) |

</details>

> See the full walkthrough and troubleshooting notes in the **[5-Minute Quickstart](docs/getting-started.md)**. For production multi-replica `backend`, active-standby `event-hub`, Nginx internal route protection, and the full environment variable reference, see the **[Deployment & Environment Guide](docs/deployment.md)**.

### Container Images

On every push to `main`, [GitHub Actions](.github/workflows/images.yml) builds, verifies, and publishes the following `linux/amd64` images to GHCR:

| GHCR Image | Contents |
| --- | --- |
| `ghcr.io/unrealm-ai/kikoteam/backend` | Backend service and bundled Web frontend static assets |
| `ghcr.io/unrealm-ai/kikoteam/event-hub` | Event Hub service and embedded PostgreSQL migrations |
| `ghcr.io/unrealm-ai/kikoteam/agent-engine` | Agent Engine, Pi / Codex runtimes, built-in rootless Podman, Sandbox Runner, and builtin-mcp |
| `ghcr.io/unrealm-ai/kikoteam/sandbox` | Standalone Sandbox Runner and builtin-mcp image for Podman mode |

```bash
docker pull ghcr.io/unrealm-ai/kikoteam/backend:latest
```

<details>
<summary>Image tagging &amp; release policy</summary>

- After verification passes, images are published under both the full SHA and 7-character short SHA; `main` HEAD also updates `latest` and `backend:verified-deploy`.
- For pinned releases, push a Git tag (e.g. `v1.2.3`) on a commit merged into `main` to publish immutable versioned images.
- Running `./start.sh` on macOS builds native local images from source by default; see the [Tagged Multi-Arch Release Spec](docs/spec/tagged-multiarch-release.md).

</details>

> [!IMPORTANT]
> **Sandbox & Security Notice**: By default, `process` mode runs tools under the Engine OS account. Set `KIKO_SANDBOX_MODE=podman` and restart the Engine to run tools for new and existing sessions inside per-Environment rootless containers. See **[Execution Modes](sandbox-runner/docs/execution-modes.md)** and **[SECURITY.md](SECURITY.md)** for setup and isolation boundaries.

---

## Architecture & Developing

- **Tech Stack**: Vue 3.5 + TypeScript + Naive UI · Go 1.26+ · Pi (`pi --mode rpc`) & Codex runtimes + Node.js 24+ · PostgreSQL 16+ (automatic Goose migrations & Advisory Lock leader election) · Local / S3-compatible storage.

### Component Map

| Component | Stack & Form | Responsibility |
| --- | --- | --- |
| [web](web/README.md) | Vue 3 + TypeScript, bundled with `backend` | AI employee workbench, task & item boards, resource library, and admin console |
| [backend](backend/README.md) | Go, sole public entry point (multi-replica) | Accounts & RBAC, resources & capability packs, engine scheduling, session routing, and internal MCP |
| [event-hub](event-hub/README.md) | Go, global single-active via PostgreSQL Advisory Lock | Automatic DB migrations, IM long connections, scheduled triggers, and result delivery |
| [agent-engine](agent-engine/README.md) | Go, multi-instance | Supervises per-session Pi / Codex runtime processes, assembles Skills/MCP, and manages native history |
| [sandbox-runner](sandbox-runner/README.md) | Go + TypeScript [builtin-mcp](sandbox-runner/builtin-mcp/README.md) | Manages session workspace directories and tool subprocesses, exposing file and managed Bash tools |

<details>
<summary>View system architecture diagram</summary>

![KIKO platform architecture diagram](docs/architecture/assets/architecture-sketch-v5.png)

More architecture references: [Architecture Overview](docs/architecture/README.md) · [Domain Model](docs/architecture/domain-model.md) · [Conversation Lifecycle](docs/architecture/conversation-lifecycle.md).

</details>

Want to contribute or run natively from source? See **[CONTRIBUTING.md](CONTRIBUTING.md)** and the **[Minimal Agent Runtime Guide](docs/operations/minimal-agent-runtime.md)** (supports native multi-process debugging via `tools/runtime.py` and `make lint` / `make check` verification). When collaborating with AI coding agents, point them to [AGENTS.md](AGENTS.md) and [AI_RULES.md](AI_RULES.md).

---

## Community & Support

- **Website & Templates**: Try KIKO Cloud at **[kikoteam.com](https://www.kikoteam.com/en/)** or browse the **[AI Employee Templates](https://www.kikoteam.com/en/templates/)**.
- **Docs & Blog**: Read the **[Online Docs](https://www.kikoteam.com/en/docs/)**, **[Official Blog](https://www.kikoteam.com/en/blog/)**, or repository **[Docs Index](docs/README.md)** ([Design & Development Index](docs/design-index.md)).
- **Feedback & Ideas**: Found a bug or missing something? Open a thread on **[GitHub Issues](https://github.com/unrealm-ai/kikoteam/issues)**.
- **Conduct & Security**: Please read our **[Code of Conduct](CODE_OF_CONDUCT.md)** before contributing and **[SECURITY.md](SECURITY.md)** for the security model and disclosure process.
- **Show Support**: **[Star](https://github.com/unrealm-ai/kikoteam)** this repository to follow along with new releases.

<a href="https://github.com/unrealm-ai/kikoteam/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=unrealm-ai/kikoteam" alt="KIKO Contributors" />
</a>

<p align="center">
  <a href="https://star-history.com/#unrealm-ai/kikoteam&Date">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date&theme=dark" />
      <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date" />
      <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date" width="880" />
    </picture>
  </a>
</p>

## License

This project is released under the **[KIKO Open Source License (Apache License 2.0 with Additional Commercial Conditions)](LICENSE)**. Personal learning and research, internal enterprise self-hosting, and private deployment for a single customer’s internal use are permitted. Operating this project or its derivative works as a multi-tenant SaaS / managed cloud offering, or removing/altering `KIKO` (`KikoTeam`) branding and copyright notices, is prohibited without written authorization. See [NOTICE](NOTICE) for third-party attributions.
