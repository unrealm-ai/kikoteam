---
title: "IM Channel Integrations: Feishu (Lark), DingTalk & WeCom"
seoTitle: "Feishu (Lark), DingTalk & WeCom Long-Lived Connection Guide"
description: "Step-by-step reference for connecting AI employees in KIKO (Kikoteam, kikoteam.com) to Feishu WebSocket, DingTalk Stream, and WeCom smart-bot long-lived connections, plus group history isolation and cross-group sharing."
directAnswer: "KIKO (Kikoteam, kikoteam.com) connects via event-hub using official outbound long-lived protocols for Feishu (WebSocket), DingTalk (Stream), and WeCom (smart-bot long-lived connection), so private-network deployments never need public inbound Webhook ports. Context is strictly isolated across DMs, groups, and Feishu threads by default, with optional cross-group sharing policies."
category: channels
order: 1
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: im-channels
tags: ["Feishu", "Lark", "DingTalk", "WeCom", "Long-Lived Connection", "Cross-Group"]
keywords: ["Feishu AI employee", "Lark AI bot", "DingTalk AI employee", "WeCom AI employee", "Feishu WebSocket", "DingTalk Stream"]
related:
  - /en/docs/automation-triggers/
  - /en/docs/security-governance/
  - /en/blog/cross-im-wecom-feishu-dingtalk/
faq:
  - q: "Do I need a public IP or open inbound ports to connect Feishu, DingTalk, or WeCom on a self-hosted private network?"
    a: "No. KIKO's event-hub initiates outbound connections using Feishu WebSocket, DingTalk Stream, and the WeCom smart-bot long-lived protocol. As long as the host can make outbound HTTPS/WSS requests to the official platform domains, messages flow both ways."
  - q: "If I add the same AI employee to multiple group chats, could confidential messages from Group A leak into Group B?"
    a: "Not by default. Every group chat, every Feishu (Lark) thread, and every user's DM maintains strictly isolated context. An employee can read recent history from another group only when an admin explicitly configures an interconnected project group or a directed one-way read policy under Group Sharing Policy."
  - q: "Does rotating or rebinding bot credentials cause legacy permissions to cross-bind to the wrong accounts?"
    a: "No. Before saving a credential rebind, the UI lists all affected allowlists/denylists, identity mappings, and group sharing rules. Once confirmed, external identity references tied to the previous credential epoch are automatically invalidated during runtime authorization to prevent cross-tenant escalation."
---

In **KIKO (Kikoteam, `kikoteam.com`)**, a single AI employee can simultaneously operate in the **Web workbench, Feishu (Lark), DingTalk, and WeCom** while sharing one set of role instructions, CapabilityPackages, and task records.

## 1. IM Channels & Web Workbench Comparison

Go to **AI Employees → select an employee → Channels** to bind each channel independently:

| Channel | Transport Protocol | Onboarding Method | Interaction & Directory Capabilities |
| :--- | :--- | :--- | :--- |
| **Feishu (Lark)** | Official WebSocket long-lived connection | **QR-code app creation**, or manual App ID / App Secret | DMs, group `@` / keyword / regex triggers, **in-place thread replies**, rich-text (`post`) parsing, Markdown & emoji reactions, department/member directory snapshot sync, recent group history & cross-group sharing |
| **DingTalk** | Official Stream long-lived connection | **QR-code registration**, or manual Client ID / Client Secret | DMs (including file attachments), group `@` triggers, inbound rich-text (`richText` text sub-items), Markdown replies, department/member directory snapshot sync |
| **WeCom** | Official smart-bot long-lived connection | Official authorization or manual Bot ID / Bot Secret (identity confirmed on first trusted message) | DMs, group `@` triggers, mixed media (`mixed` text sub-items) & quoted-text parsing, recent group history window, contact keyword search & **admin-forwarded verification code mapping** |
| **Web Workbench** | Same-origin HTTP + SSE | Enabled by default upon employee creation | Persistent fixed DM, multi-user multi-employee Web group chats, DM project file tree & drag-and-drop uploads, live task progress cards |

> [!WARNING]
> **Current rich-text and attachment boundaries**: Across all three IM channels, rich-text and mixed messages preserve titles, text, links, `@` mentions, code blocks, and quoted text in original order. **Standalone inbound images and voice messages are currently skipped as placeholders** and are not downloaded or sent to the model. To analyze documents, spreadsheets, or video files, upload attachments via **Web DM** or **DingTalk DM**.

## 2. Key Onboarding Practices

1. **Three independent status signals**: Channel cards separately report **Config saved**, **Credentials verified**, **Connection online**, and the latest genuine send/receive timestamp — saving credentials is never confused with an active connection.
2. **Feishu permission diagnostics**: Apps created via Feishu QR scan request directory visibility by default. The UI reads the live permission observation table for the active credential epoch and offers a one-click re-authorization link whenever scopes are missing.
3. **Directory snapshots**: Feishu (Lark) and DingTalk support drilling down the org tree and recursive **include sub-departments** rules, with fresh snapshots valid for **24 hours**. Because WeCom does not expose an org tree API for this integration, search contacts under **Resources → Channel Directory & Identity Verification** and complete verification-code binding — **unmapped search IDs cannot be added directly to allowlists**.
4. **Unified Usage Config**: User, department, and group allowlists/denylists (deny takes precedence), along with keyword and regex trigger rules across all channels, are managed centrally in the employee's **Unified Usage Config**; the credential form handles only keys and enable/disable toggles.

## 3. Group History Isolation & Cross-Group Sharing

By default, every group chat, every Feishu (Lark) thread, and every DM is **context-isolated**. When teams need cross-group summaries — such as a PMO assistant combining an **Engineering** group and a **QA** group into a daily report, or relaying customer issues from a **WeCom external group** into an internal **Feishu engineering group** — configure one of two modes under **Group Sharing Policy**:

1. **Shared Project Group (Bidirectional)**: Place related groups for the same project into an interconnected set so authorized invocations can read recent context from sibling groups according to policy;
2. **Directed Info Sync (One-Way)**: Grant designated members or target groups **one-way read access** to recent history from specified source groups, preventing internal discussions from leaking backward.

> [!IMPORTANT]
> **Selecting a group in the UI**, **permission to invoke the employee**, **permission to use a CapabilityPackage**, and **permission to read another group's history** are **4 completely independent permissions**. `backend` verifies every single one before execution.
