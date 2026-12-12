<div align="center">
  <h1><img src="web/public/brand/mark.svg" alt="KIKO" height="36" align="absmiddle" />&nbsp; KIKO · KikoTeam</h1>
  <p>An open-source enterprise AI employee platform that packages role responsibilities, Skill SOPs, and business MCP tools into dedicated AI teammates collaborating across Web, Feishu (Lark), DingTalk, and WeCom.</p>
  <p>Use your existing Codex subscription to summon an AI employee that takes on tasks, follows through, and reports back when the work is done.</p>
  <p><a href="README.md">简体中文</a> · <b>English</b></p>
  <p>
    <a href="https://www.kikoteam.com/en/">Website</a> ·
    <a href="https://www.kikoteam.com/en/templates/">Templates</a> ·
    <a href="https://www.kikoteam.com/en/docs/">Online Docs</a> ·
    <a href="https://www.kikoteam.com/en/blog/">Blog</a> ·
    <a href="#screenshots">Screenshots</a> ·
    <a href="#real-world-cases">Cases</a> ·
    <a href="#quick-start">Quick Start</a> ·
    <a href="docs/deployment.md">Deployment</a> ·
    <a href="docs/README.md">Docs Index</a> ·
    <a href="https://github.com/unrealm-ai/kikoteam/issues">Discussions &amp; Issues</a>
  </p>
  <p>
    <a href="https://github.com/unrealm-ai/kikoteam/actions/workflows/images.yml"><img alt="Images" src="https://img.shields.io/github/actions/workflow/status/unrealm-ai/kikoteam/images.yml?label=images&labelColor=black&logo=githubactions&logoColor=white&style=flat-square" /></a>
    <a href="https://github.com/unrealm-ai/kikoteam/graphs/contributors"><img alt="Contributors" src="https://img.shields.io/github/contributors/unrealm-ai/kikoteam?color=c4f042&labelColor=black&style=flat-square" /></a>
    <a href="https://github.com/unrealm-ai/kikoteam/stargazers"><img alt="Stars" src="https://img.shields.io/github/stars/unrealm-ai/kikoteam?logo=github&style=flat-square" /></a>
    <a href="https://github.com/unrealm-ai/kikoteam/network/members"><img alt="Forks" src="https://img.shields.io/github/forks/unrealm-ai/kikoteam?style=flat-square" /></a>
    <a href="https://github.com/unrealm-ai/kikoteam/issues"><img alt="Issues" src="https://img.shields.io/github/issues/unrealm-ai/kikoteam?style=flat-square" /></a>
    <br />
    <a href="backend/go.mod"><img alt="Go" src="https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white&style=flat-square" /></a>
    <a href="web/package.json"><img alt="Vue" src="https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vuedotjs&logoColor=white&style=flat-square" /></a>
    <a href="sandbox-runner/builtin-mcp/package.json"><img alt="Node.js" src="https://img.shields.io/badge/Node.js-24+-339933?logo=nodedotjs&logoColor=white&style=flat-square" /></a>
    <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/License-Apache_2.0_with_Conditions-blue?style=flat-square" /></a>
  </p>
</div>

## Editions

- **Hosted Cloud**: [kikoteam.com](https://www.kikoteam.com/en/) — Launch directly in your browser with isolated workspace data and zero ops overhead.
- **Open-Source Self-Hosted**: Full source code in this repository. Start locally with `./start.sh` or deploy containers inside your private network, keeping model credentials and business data in your own environment.

## Screenshots

All screenshots below are captured from the live production environment at [kikoteam.com](https://www.kikoteam.com/en/), showcasing **Parallel Chat & Background Tasks · AI Employee Marketplace · Enterprise IM Integration · Admin Console**:

<p align="center">
  <img src="docs/assets/readme/preview-carousel.gif" alt="KIKO UI carousel preview: parallel chat and background tasks, AI employee marketplace, enterprise IM integration, and admin console" width="100%" />
</p>

<details>
<summary>🔍 Expand high-resolution screenshots and end-to-end interactive walkthrough</summary>

<table>
  <tr>
    <td align="center">
      <img src="docs/assets/readme/chat-tasks.png" alt="Foreground chat and parallel background tasks" />
      <br /><sub><b>Split-screen Chat + Background Tasks</b> (unblocked conversation, parallel multi-task execution)</sub>
    </td>
    <td align="center">
      <img src="docs/assets/readme/market.png" alt="AI Employee Marketplace and sample sandboxes" />
      <br /><sub><b>AI Employee Marketplace</b> (interactive sample scenarios + category / industry / tag filters)</sub>
    </td>
  </tr>
  <tr>
    <td align="center">
      <img src="docs/assets/readme/im-channels.png" alt="Enterprise IM outbound long-lived connections" />
      <br /><sub><b>Enterprise IM Integration</b> (Feishu / WeCom / DingTalk long connections, group history &amp; directory sync)</sub>
    </td>
    <td align="center">
      <img src="docs/assets/readme/admin-console.png" alt="Enterprise admin console and managed model billing" />
      <br /><sub><b>Enterprise Admin Console</b> (platform accounts, managed models, credit billing &amp; global policies)</sub>
    </td>
  </tr>
  <tr>
    <td align="center">
      <img src="docs/assets/readme/skills.png" alt="Official Skill library" />
      <br /><sub><b>Official Skill Library</b> (12 ready-to-use enterprise SOP workflow packages)</sub>
    </td>
    <td align="center">
      <img src="docs/assets/readme/plugins.png" alt="Official MCP plugin ecosystem" />
      <br /><sub><b>Official MCP Plugins</b> (Feishu Cloud Docs, GitHub, CRM, market data &amp; web search)</sub>
    </td>
  </tr>
</table>

<p align="center">
  <img src="docs/assets/demo-overview.gif" alt="KIKO end-to-end workflow preview: pick a template, delegate tasks, run parallel background work while chatting, and download deliverable reports" width="100%" />
  <br /><sub><b>End-to-End Interactive Demo</b> (Pick template → Delegate task → Chat while running → Download report)</sub>
</p>

</details>

## Real-World Cases

<details>
<summary><strong>🎨 Case 1: Content Operations Editor — Brand Poster &amp; Promo Video from a Single Prompt</strong></summary>

- **Delegation**: Inside the *Content Operations Editor* thread, ask: *"Create a 1080×1080 social launch poster for `kikoteam.com`"* and *"Create a short promotional video."*
- **Background Delivery**: The background task verifies official site copy and brand palette, delivering 3 downloadable artifacts in `263.9s` (`kiko_debut_poster_1080x1080.png`, thumbnail, and `kiko_debut_poster_spec.md`). In the same session, it calls `generate_video` to render a 10-second vertical promo clip saved under `project/outputs/videos/`.
- **Highlight**: Iterate on layout and aspect ratio right in foreground chat while heavy rendering and asset organization run quietly in the shared project directory—ready for instant preview or download.

<table>
  <tr>
    <td align="center"><img src="docs/assets/readme/chat-workbench.png" alt="Chat-while-working workbench and shared project files" /><br /><sub><b>Video generation in chat + shared project folder</b></sub></td>
    <td align="center"><img src="docs/assets/readme/task-artifacts.png" alt="Online preview of background task and poster artifacts" /><br /><sub><b>Background task artifact preview &amp; download</b></sub></td>
  </tr>
</table>

</details>

<details>
<summary><strong>⚡ Case 2: Handling Two Urgent Support Escalations in Parallel — With Strict Approval Boundaries</strong></summary>

- **Delegation**: Track two urgent customer tickets simultaneously inside one thread: `ORD-1042` (lost pickup-station parcel) and `ORD-1087` (wrong model shipped ahead of a customer event tomorrow morning).
- **Background Delivery**: Automatically split into two isolated background tasks running in parallel (`19.8s` and `46.8s`). After checking dispatch logs, the employee outputs `ORD-1087_case_report.md` along with ready-to-send customer response scripts.
- **Highlight**: Strict adherence to authorization boundaries—**without explicit human approval, it only reads data, modifies zero orders, and sends zero external messages**. It lays out *Option A (Exchange)* vs. *Option B (Return + Reship)* for a human decision before continuing right from the chat composer.

<p align="center">
  <img src="docs/assets/readme/case-parallel-orders.png" alt="Parallel investigation results, draft reply, and report for urgent ticket ORD-1087" width="96%" />
</p>

</details>

<details>
<summary><strong>🛡️ Case 3: Per-Surface Capability Authorization — Fine-Grained DM, Group &amp; Trigger Isolation</strong></summary>

- **Setup**: Attach 4 versioned capability packages (`v1`)—including core delivery, Zhipu Web Search, and Exa Public Web Search—to the *Content Operations Editor*.
- **Access Control**: Independently scope every capability package across **DM / Group Chat / Trigger** surfaces, re-checking permissions and account status before each turn. Manual package version upgrades never disrupt in-flight task turns.

<p align="center">
  <img src="docs/assets/readme/case-capability-packages.png" alt="AI employee capability packages and per-surface authorization settings" width="96%" />
</p>

</details>

## Features

<details>
<summary><strong>🤖 AI Employees &amp; Template Marketplace</strong> — Launch roles in one click and reuse team configurations</summary>
<ul>
  <li>Ships with 7 official role templates (Business Data Analyst, Meeting Follow-up Coordinator, Customer Follow-up Assistant, Content Operations Editor, User Feedback Analyst, Engineering Delivery Assistant, Market Briefing Specialist) and 3 interactive sample scenarios, filterable by category, industry, and tag</li>
  <li>Build new roles conversationally with the <em>KIKO Assistant</em>, or define custom responsibilities, models, and capability packs and publish them as reusable workspace templates</li>
  <li>Instantiating a template creates an independent copy so later edits never interfere with each other</li>
</ul>
</details>

<details>
<summary><strong>💬 Chat-While-Working &amp; Background Tasks</strong> — Keep chatting while heavy work runs in parallel</summary>
<ul>
  <li>The foreground thread clarifies requirements and reports progress while file parsing, multi-step analysis, and tool execution spin off into background tasks</li>
  <li>Keep chatting while tasks run; steer or queue extra instructions mid-run, stop anytime, archive, or replay full execution traces</li>
  <li>Every business session gets a persistent project directory supporting file uploads, search/edit, script execution, and artifact preview/download</li>
</ul>
</details>

<details>
<summary><strong>📱 Workplace IM Channels &amp; Triggers</strong> — Native Feishu, DingTalk &amp; WeCom integrations running 24/7</summary>
<ul>
  <li>Connects via outbound long-lived links—Feishu WebSocket, DingTalk Stream, and WeCom bots—with <strong>no public inbound IM ports required</strong></li>
  <li>Supports DMs, group chat collaboration, and controlled cross-group history sharing, delivering outputs straight to target project groups</li>
  <li>Built-in Cron schedules, one-time reminders, and GitHub / signed generic Webhook event triggers to react to business events automatically</li>
</ul>
</details>

<details>
<summary><strong>🤝 Human-in-the-Loop &amp; Multi-Employee Handoffs</strong> — Keep humans on critical decisions and close cross-role loops</summary>
<ul>
  <li>AI employees send structured approval cards to designated owners at critical checkpoints and resume automatically from the original context once answered</li>
  <li>Hand off work items across AI employees for review and acceptance, tracked on a unified three-column item board</li>
</ul>
</details>

<details>
<summary><strong>🧩 Skills &amp; MCP Plugin Ecosystem</strong> — Follow team SOPs and connect directly to real systems</summary>
<ul>
  <li>12 built-in official Skills (weekly report rollup, Excel merge &amp; audit, ledger reconciliation, executive slide deck builder, GitHub PR review, video editing, and more), plus custom imports via ZIP, GitHub, or Markdown</li>
  <li>Built-in official plugin catalog (GitHub, Tavily, Exa, Zhipu Search, Feishu Cloud Docs, Tencent Meeting Notes, DingTalk To-Do, Fxiaoke CRM, Amap, A-share market data, plus managed text-to-image / text-to-video) and any remote HTTP MCP server (no auth / API key / Bearer / OAuth)</li>
  <li>11 built-in sandbox file and managed Bash tools (<code>read</code> / <code>write</code> / <code>edit</code> / <code>grep</code> / <code>find</code> / <code>ls</code> and <code>bash_*</code>)</li>
</ul>
</details>

<details>
<summary><strong>🔐 Multi-Model Routing &amp; Access Boundaries</strong> — Switch LLMs freely with fine-grained permissions</summary>
<ul>
  <li>Compatible with OpenAI Chat Completions, OpenAI Responses, and Anthropic Messages protocols (DeepSeek, OpenAI, Claude, and compatible gateways)</li>
  <li>Member/department allowlists and denylists, cross-group sharing controls, and per-surface tool policies (DM, group chat, trigger)</li>
  <li>Model keys and plugin credentials are encrypted at rest and never echoed by APIs; supports managed model proxy and credit settlement</li>
</ul>
</details>

> 🚧 **On the Roadmap**: Containerized strong-isolation sandboxes, local stdio plugin process hosting, and group-chat image &amp; voice understanding (see [Feature Status](docs/README.md#功能状态) for details).

## Tech Stack

- **Frontend**: Vue 3.5 + TypeScript + Vite + Naive UI
- **Backend &amp; Orchestration**: Go 1.26+ (Backend / Event Hub / Agent Engine / Sandbox Runner)
- **Execution Runtime**: Pi (`pi --mode rpc`) + Node.js 24+ (TypeScript Builtin MCP)
- **Data &amp; Storage**: PostgreSQL 16+ (automatic Goose migrations &amp; Advisory Lock leader election) + local storage / S3-compatible object storage
- **Workplace IM**: Feishu WebSocket / DingTalk Stream / WeCom Bot long-lived connections

## Quick Start

On **macOS** or **Linux**, ensure **Docker Engine + Docker Compose v2** is installed and port `18080` is free (no need to install Go, Node.js, Python, or PostgreSQL on the host; if Docker is missing, `./start.sh` guides you through the official installation):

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

> See the full walkthrough and troubleshooting notes in the **[5-Minute Quickstart](docs/getting-started.md)**.

## Self-Hosting Guide

Production deployments support multi-replica `backend`, active-standby `event-hub`, and multi-instance `agent-engine`. For full topology details, Nginx rules to block internal routes, and the complete environment variable reference, see the **[Deployment &amp; Environment Guide](docs/deployment.md)**.

### Container Images

On every push to `main`, [GitHub Actions](.github/workflows/images.yml) builds, verifies, and publishes the following `linux/amd64` images to GHCR:

| GHCR Image | Contents |
| --- | --- |
| `ghcr.io/unrealm-ai/kikoteam/backend` | Backend service and bundled Web frontend static assets |
| `ghcr.io/unrealm-ai/kikoteam/event-hub` | Event Hub service and embedded PostgreSQL migrations |
| `ghcr.io/unrealm-ai/kikoteam/agent-engine` | Agent Engine, Pi runtime, Sandbox Runner, and builtin-mcp |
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
> **Security Notice**: The current sandbox implementation (`sandbox-runner` and `builtin-mcp`) uses persistent directories plus subprocesses under the same OS user account and **does not provide OS-level or container-level security isolation**. Grant script execution only to trusted members, and read **[SECURITY.md](SECURITY.md)** before deploying to production.

## Architecture &amp; Local Development

### Component Map

| Component | Stack &amp; Form | Responsibility |
| --- | --- | --- |
| [web](web/README.md) | Vue 3 + TypeScript, bundled with `backend` | AI employee workbench, task &amp; item boards, resource library, and admin console |
| [backend](backend/README.md) | Go, sole public entry point (multi-replica) | Accounts &amp; RBAC, resources &amp; capability packs, engine scheduling, session routing, and internal MCP |
| [event-hub](event-hub/README.md) | Go, global single-active via PostgreSQL Advisory Lock | Automatic DB migrations, IM long connections, scheduled triggers, and result delivery |
| [agent-engine](agent-engine/README.md) | Go, multi-instance | Supervises per-session `pi --mode rpc` processes, assembles Skills/MCP, and manages native history |
| [sandbox-runner](sandbox-runner/README.md) | Go + TypeScript [builtin-mcp](sandbox-runner/builtin-mcp/README.md) | Manages session workspace directories and tool subprocesses, exposing file and managed Bash tools |

<details>
<summary>View system architecture diagram</summary>

![KIKO platform architecture diagram](docs/architecture/assets/architecture-sketch-v5.png)

More architecture references: [Architecture Overview](docs/architecture/README.md) · [Domain Model](docs/architecture/domain-model.md) · [Conversation Lifecycle](docs/architecture/conversation-lifecycle.md).

</details>

For local source development, native multi-process debugging (`tools/runtime.py`), and `make lint` / `make check` verification, see **[CONTRIBUTING.md](CONTRIBUTING.md)** and the **[Minimal Agent Runtime Guide](docs/operations/minimal-agent-runtime.md)**. When working with AI coding agents, point them to [AGENTS.md](AGENTS.md) and [AI_RULES.md](AI_RULES.md).

## Documentation

- **Getting Started**: [Docs Index](docs/README.md) · [5-Minute Quickstart](docs/getting-started.md)
- **User Guides**: [AI Employees, Skills &amp; MCP Plugins](docs/guides/employees-and-capabilities.md) · [IM Channels, Triggers &amp; Human-in-the-Loop](docs/guides/channels-and-collaboration.md)
- **Deployment &amp; Security**: [Deployment &amp; Environment Guide](docs/deployment.md) · [Security Model &amp; Checklist](SECURITY.md)
- **Development**: [Contributing Guide](CONTRIBUTING.md) · [Design &amp; Development Index](docs/design-index.md)

## Contributors

Issues and pull requests are welcome! Before contributing, please read [CONTRIBUTING.md](CONTRIBUTING.md) and our [Code of Conduct](CODE_OF_CONDUCT.md).

<a href="https://github.com/unrealm-ai/kikoteam/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=unrealm-ai/kikoteam" alt="Contributors" />
</a>

## Star History

<a href="https://star-history.com/#unrealm-ai/kikoteam&Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date&theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date" />
    <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date" />
  </picture>
</a>

## License

This project is released under the **[KIKO Open Source License (Apache License 2.0 with Additional Commercial Conditions)](LICENSE)**. Personal learning and research, internal enterprise self-hosting, and private deployment for a single customer’s internal use are permitted. Operating this project or its derivative works as a multi-tenant SaaS / managed cloud offering, or removing/altering `KIKO` (`KikoTeam`) branding and copyright notices, is prohibited without written authorization. See [NOTICE](NOTICE) for third-party attributions.
