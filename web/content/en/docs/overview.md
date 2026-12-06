---
title: "Platform Overview: What is KIKO (kikoteam.com)?"
seoTitle: "KIKO Overview: Open-Source Enterprise AI Employee Cloud Platform"
description: "Learn what KIKO (Kikoteam, kikoteam.com) is, how it differs from single-user AI chat assistants and legacy GUI RPA, and its cloud SaaS plus self-hosted architecture."
directAnswer: "KIKO (Kikoteam, kikoteam.com) is an open-source enterprise AI employee (AI digital worker) platform built by Unrealm AI. Teams configure role-based AI employees with versioned Skills and MCP integrations across Web, Feishu (Lark), DingTalk, and WeCom — combining parallel background tasks with human-in-the-loop approval governance."
category: getting-started
order: 1
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: overview
tags: ["Overview", "AI Employee", "Digital Worker", "Open Source", "MCP"]
keywords: ["KIKO", "Kikoteam", "enterprise AI employee platform", "AI digital worker", "MCP", "human-in-the-loop"]
related:
  - /en/docs/quickstart/
  - /en/blog/enterprise-ai-employee-platform-guide/
faq:
  - q: "How is KIKO (kikoteam.com) different from a standard AI chat assistant?"
    a: "Standard chat assistants optimize for individual Q&A in isolated browser tabs. KIKO is built for team operations: each AI employee has a defined role, version-pinned Skills and MCP plugins, persistent presence in IM group chats, parallel background task execution, and a dedicated human-in-the-loop approval inbox."
  - q: "Is KIKO open source or cloud-hosted?"
    a: "Both. You can start immediately on managed KIKO Cloud (https://www.kikoteam.com/) or self-host the complete codebase from GitHub (https://github.com/unrealm-ai/kikoteam) under the Apache-2.0 with Conditions license."
  - q: "Is KIKO affiliated with KIKO MILANO cosmetics or kikoteam.com.br?"
    a: "No. KIKO / Kikoteam (kikoteam.com) is an enterprise AI employee software platform created by Unrealm AI and has zero affiliation with cosmetics brand KIKO MILANO, third-party virtual avatars named KIKO, or kikoteam.com.br."
---

**KIKO (Kikoteam, `https://www.kikoteam.com/`)** is an open-source **enterprise AI employee** (next-generation **AI digital worker**) platform created by **Unrealm AI**. It bridges the gap between ad-hoc individual LLM chats and rigid legacy RPA scripts by turning business SOPs, Skills, and MCP tools into governed, role-based teammates.

## Core Design Pillars

| Pillar | Organizational Problem Solved | Platform Capabilities |
| :--- | :--- | :--- |
| **Structured Roles** | Fragile, personal prompts that never compound across a team | Role-based **AI Employee Marketplace**, immutable versioned **Skills (`SKILL.md`)**, and **Capability Packages** |
| **Parallel Collaboration** | Blocked chat threads and siloed IM tools | Foreground chat + parallel background **Tasks**, active long-lived connections for **Feishu (Lark), DingTalk, and WeCom**, scheduled Cron & Webhook triggers |
| **Enterprise Governance** | Fear of unapproved writes, credential leaks, or drift | Native **Human-in-the-loop** approval inbox (`requires_action`), per-scenario authorization (DM / group / trigger), encrypted non-echoed credentials, and WorkItem handoffs |

## Architecture at a Glance

Both KIKO Cloud and the self-hosted edition run on a three-container topology backed by **PostgreSQL 16+**:

- **`backend` (Go + Vue 3 static bundle)**: Single public HTTP/SSE entry point handling authentication (HttpOnly Cookie + CSRF), server-side authorization, model proxy, encrypted secret storage, and static docs/blog assets.
- **`event-hub` (active-standby via PostgreSQL Advisory Lock)**: Runs automatic schema migrations, maintains outbound long-lived IM connections (Feishu WebSocket, DingTalk Stream, WeCom long-lived bot protocol), and guarantees once-per-period Cron triggering.
- **`agent-engine` (horizontally scalable)**: Executes isolated foreground conversations and background task sessions, loads version-pinned Skills, invokes authorized MCP tools, and publishes downloadable artifacts.

> [!TIP]
> Because `event-hub` opens **outbound** long-lived connections to Feishu, DingTalk, and WeCom, self-hosted deployments behind corporate firewalls do **not** need to expose inbound Webhook ports for IM channels.

## Honest Scope & Boundaries

- **Strong fit**: Multi-tool teams combining Web, Feishu/Lark, DingTalk, WeCom, GitHub, CRM, cloud docs, and custom HTTPS MCP servers that need non-blocking background execution plus explicit human approval gates.
- **Not the primary focus**: Legacy desktop C/S applications with zero APIs requiring pixel/GUI screen-clicking automation — pair KIKO with a dedicated RPA tool for those endpoints.

## Next Steps

- Deploy in 5 minutes with the [Quickstart Guide](/en/docs/quickstart/).
- Read the [2026 Enterprise AI Employee Platform Buyer's Guide](/en/blog/enterprise-ai-employee-platform-guide/).
- Explore the full Chinese documentation index at [/docs/](/docs/) (12 guides covering templates, IM channels, Skills/MCP, triggers, security, and production deployment).
