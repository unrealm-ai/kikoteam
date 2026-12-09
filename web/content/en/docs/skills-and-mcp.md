---
title: "Capability Packages, Skills & MCP Plugins Guide"
seoTitle: "Skills Library & MCP Plugin Guide (12 Official Skills + 12 MCP)"
description: "Explore the 12 built-in official Skills and 12 official MCP plugins in KIKO (Kikoteam, kikoteam.com) — including WeChat Official Account, Feishu Docs, DingTalk To-Do, Fxiaoke CRM, and GitHub — plus import methods and custom remote HTTPS MCP integration."
directAnswer: "KIKO (Kikoteam, kikoteam.com) ships with 12 official Skill SOP packages and 12 official MCP plugins out of the box, supports importing custom Skills via ZIP, public GitHub repository, or Markdown, and connects to any remote HTTPS MCP server (none, API Key/Bearer, or OAuth 2.0). All assets are version-pinned inside CapabilityPackages before assignment to AI employees."
category: capabilities
order: 1
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: skills-and-mcp
tags: ["MCP", "Skill", "CapabilityPackage", "Feishu MCP", "Fxiaoke CRM", "GitHub"]
keywords: ["MCP plugins", "Feishu MCP", "DingTalk MCP", "Fxiaoke CRM MCP", "Skill packages", "KIKO plugins"]
related:
  - /en/docs/core-concepts/
  - /en/docs/employee-market/
  - /en/docs/security-governance/
faq:
  - q: "Can KIKO connect to our internal, custom-built MCP servers?"
    a: "Yes. Open Resources -> Plugins, click Add Plugin, and provide the remote HTTP/HTTPS MCP endpoint and authentication method. On self-hosted deployments, explicitly allow private-network subnets via KIKO_MCP_PRIVATE_CIDRS; loopback and link-local addresses are permanently blocked."
  - q: "If I update a Skill, will running tasks suddenly change behavior?"
    a: "No. Publishing a Skill always produces an immutable version directory. Attached CapabilityPackages remain pinned to their bound version, so historical and in-flight sessions keep their original snapshot. New versions take effect for future tasks only after an admin explicitly upgrades and saves the package."
  - q: "Can MCP plugin credentials be shared across a workspace or isolated per AI employee?"
    a: "Both are supported. KIKO offers Workspace Shared Connections and Employee-Dedicated Accounts. Credentials are validated via live initialize and tools/list probes before encrypted storage and are never echoed in plaintext after saving."
---

In **KIKO (Kikoteam, `kikoteam.com`)**, a **Skill** defines *how* work should be performed (standards, checklists, and scripts), an **MCP Plugin** provides *which external systems* can be reached, and a **CapabilityPackage** pins both to immutable versions and grants scenario-scoped access to AI employees.

## 1. Twelve Built-In Official Skills

Each Skill is a standard directory anchored by a top-level `SKILL.md` file, optionally bundled with `scripts/` (Python, Bash, etc.), `templates/`, and `references/`:

| Slug | Official Name | Category | Typical Deliverables & Use Cases |
| :--- | :--- | :--- | :--- |
| `status-report` | Weekly Status & Risk Report | Collaboration | Structured weekly reports covering progress, risks, blockers, and next-week plans |
| `minimax-xlsx` | Excel Merge & Formula Check | Market & Data | Multi-sheet merging, column alignment, formula verification, and operating reports |
| `reconciliation` | Ledger Reconciliation | Market & Data | Cross-checks two statements or ledgers, outputting variance line items and summaries |
| `market-close` | A-Share Market Close Brief | Market & Data | Timestamped market close reviews built from live index and stock quotes |
| `synthesize-research` | User Feedback Synthesis | Research | Extracts recurring pain points and clusters needs from interviews, tickets, or reviews |
| `competitive-brief` | Competitive & Industry Brief | Research | Compares product positioning, feature changes, and public market shifts |
| `tavily-search` | Tavily Web Search & Verification | Research | Multi-source public web lookup and cross-source fact verification |
| `kb-article` | Support FAQ Authoring | Sales & Service | Converts ad-hoc Q&A and troubleshooting logs into standardized knowledge base articles |
| `draft-content` | Multi-Channel Content Draft | Content Ops | Drafts posts and messages for WeChat Official Accounts, communities, WeCom, or email |
| `pptx-generator` | Presentation PPT Builder | Content Ops | Produces structured, editable slide decks |
| `video-editing` | Video Editing & Assembly | Content Ops | Trims and combines uploaded videos, images, and audio (32 MiB per-file limit) into downloadable MP4s |
| `code-review` | GitHub PR Review | Engineering | Inspects diffs for edge cases, defects, and convention compliance |

### Four Ways to Import Custom Skills

Under **Resources → Skills**, workspace admins can add Skills via:

1. **ZIP archive upload**: Preserves the complete directory layout (`SKILL.md`, `scripts/`, `templates/`, `references/`);
2. **Public GitHub repository import**: Specify repository URL, branch/tag (`ref`), and subdirectory to validate and pull an immutable snapshot;
3. **Markdown file import**: Ideal for lightweight single-file `SKILL.md` SOPs;
4. **Inline editor**: Author and iterate directly inside the browser.

## 2. Twelve Official MCP Plugins & Custom Extensions

Under **Resources → Plugins**, built-in official plugins fall into no-auth and account-connected groups:

| Group | Official Plugins | Typical Integrations |
| :--- | :--- | :--- |
| **No-Auth (2)** | `A-Share Quick Quote`, `Exa Public Web Search` | Ready to use with zero API keys — attach to a CapabilityPackage and scope access |
| **Office & Collaboration (3)** | `Feishu Docs`, `DingTalk To-Do`, `Tencent Meeting Transcripts` | Read/write docs & wikis, pull meeting transcripts, sync cross-platform action items |
| **Business & Engineering (4)** | `Fxiaoke CRM` (纷享销客 CRM), `GitHub`, `WeChat Official Account`, `Amap` (Gaode Maps) | Deal/account tracking, PR/Issue workflows, WeChat draft box management, visit route planning |
| **Data & Search (3)** | `10jqka A-Share Market Data`, `Zhipu Web Search`, `Tavily Web Search` | Deep market data queries and multi-engine live web verification |

> [!TIP]
> **Platform default multimodal capabilities (optional on KIKO Cloud)**: Alongside the Skills and MCP plugins above, KIKO Cloud includes built-in **official text-to-image** and **official text-to-video** capabilities. For long-running or credit-heavy multimodal jobs, configure role instructions to present a storyboard and estimated credit cost for human approval before batch generation.

### Authentication Modes for Remote HTTPS MCP Servers

| Auth Mode | When to Use |
| :--- | :--- |
| `none` | Public read-only endpoints or controlled internal endpoints without authentication |
| `api_key` / `bearer` | Supports workspace shared connections or employee-dedicated accounts; credentials are encrypted at rest and injected at runtime by `backend` |
| `oauth` (OAuth 2.0) | Browser-based OAuth authorization directly on the employee detail page with automatic token refresh (e.g. GitHub) |

## 3. Assigning Resources to an AI Employee

1. Open the target employee's **Capability Packages & Authorization** tab and create or edit a CapabilityPackage (loose tools cannot be attached directly outside a package).
2. Select required Skills (automatically pinned to their latest version) and MCP plugins, then tick only the **minimum tool subset** needed.
3. Configure separate allowlists and denylists across **DM**, **group chat**, and **trigger** contexts (**deny takes precedence**).
4. Save to apply immediately to new conversations and tasks. Revoking a plugin account affects every CapabilityPackage that references it, while still allowing admins to edit or disable the packages themselves.
