---
title: "WeCom for Customers, Feishu for R&D, DingTalk for Approvals? Bridge IM Silos with One AI Employee"
seoTitle: "Cross-IM AI Employee Playbook: Connecting WeCom, Feishu (Lark) & DingTalk"
description: "Solve a classic multi-IM bottleneck — customer chats in WeCom, R&D in Feishu (Lark), and approvals in DingTalk. Learn how KIKO (Kikoteam, kikoteam.com) connects all three securely with long-lived connections, one-way sharing, and permission isolation."
directAnswer: "Many growth-stage organizations run WeCom for external customers, Feishu (Lark) for product/engineering docs, and DingTalk for admin approvals and to-dos — leaving single-IM native AI trapped inside vendor walls. KIKO (Kikoteam, kikoteam.com) connects a single AI employee to all three platforms simultaneously over official outbound long-lived connections, pairing default isolation with explicit one-way cross-group sharing and human approval gates."
category: practice
order: 6
diagram: cross-im
publishedAt: "2026-12-06"
updatedAt: "2026-12-06"
translationKey: cross-im-wecom-feishu-dingtalk
tags: ["Cross-IM Collaboration", "WeCom", "Feishu", "DingTalk", "Playbook"]
keywords: ["connect WeCom and Feishu", "cross-IM AI employee", "Feishu DingTalk WeCom integration", "WeCom AI assistant", "enterprise multi-IM workflow", "KIKO", "Kikoteam"]
related:
  - /en/docs/im-channels/
  - /en/docs/human-in-the-loop/
  - /en/docs/security-governance/
faq:
  - q: "If a WeCom customer group and an internal Feishu (Lark) engineering group connect to the same AI employee, can customers see internal messages?"
    a: "No. KIKO isolates every group chat's context by default. Even when cross-group sharing is explicitly enabled, you can configure one-way directional sync — for example, letting the internal Feishu group read recent WeCom customer feedback while strictly blocking reverse exposure — and require human approval on every external reply draft."
  - q: "WeCom doesn't expose a full org tree to our bot — how do admins restrict who can invoke the AI employee?"
    a: "Under Resources -> Channel Directory & Identity Verification in KIKO, admins search WeCom contacts by keyword and share a verification code to complete binding. Only a verified callback ID can be added to an AI employee's authorized scope; unverified search IDs cannot be granted access."
  - q: "Does connecting all three IM platforms require a separate relay server or open public inbound ports?"
    a: "No. KIKO's event-hub uses official outbound long-lived protocols — Feishu WebSocket, DingTalk Stream, and the WeCom intelligent bot long-lived connection. An intranet server only needs standard outbound internet access to stay connected to all three."
---

Ask the COO or VP of Engineering at a 50–500 person company in China which workplace chat platform they use, and the honest answer is rarely "just one." Most run **all three**:

- **WeCom** for external WeChat customers, channel partners, and after-sales support groups;
- **Feishu (Lark)** for product PRDs, cloud documents, and engineering collaboration;
- **DingTalk** for attendance, finance approvals, legacy to-dos, or parent-group/supply-chain threads.

Because each platform's native AI is locked inside its own ecosystem, manually ferrying information between apps becomes one of the team's largest hidden productivity taxes.

## A Typical Cross-IM Breakdown: 6 Manual Handoffs for One Customer Bug

Without a cross-IM AI employee, a routine support escalation often drags through six manual hops:

1. A customer reports an order or feature issue in a **WeCom support group** across ten fragmented messages.
2. Support/CSM manually screenshots and pastes the thread into a **Feishu (Lark) engineering group** to ask if it is a bug.
3. Engineers debate inside Feishu, paste a **GitHub PR** link, and ship a fix.
4. A project manager jumps into **DingTalk To-Do** to update milestones and manually tweaks notes in **Fxiaoke CRM**.
5. The next day, support realizes nobody followed up and `@mentions` engineering again in Feishu to confirm status.
6. Finally, someone manually drafts an apology and resolution note and sends it back to the **WeCom customer group**.

## Building a Governed Triple-IM Loop with KIKO (`kikoteam.com`)

In **KIKO (Kikoteam, `kikoteam.com`)**, a single role definition and Capability Package can connect simultaneously to all three IM long-lived channels and MCP (Model Context Protocol) plugins — with **explicit security boundaries at every hop**:

| Stage | Channel / Plugin | Action Performed by the AI Employee | Permission & Security Boundary |
| :--- | :--- | :--- | :--- |
| **1. Issue Intake** | WeCom (long-lived connection) | Captures recent customer messages, filters noise, and extracts customer name, symptoms, repro clues, and severity | Triggered only by authorized support/CSM staff; never sends unapproved replies to customers |
| **2. Cross-Group Sync** | Feishu (Lark) (WebSocket + Feishu Cloud Docs MCP) | Posts a structured issue card in the internal R&D group using a **one-way read rule** and searches existing FAQs/docs | **One-way sync**: internal group reads customer summary; customer group can never read internal threads |
| **3. Engineering Triage** | GitHub MCP + DingTalk To-Do MCP | Links recent PRs/commits, outputs debugging leads, and drafts follow-up tasks | Capability Package scoped read-only per group; writes and ticket creation require separate grants |
| **4. Human Confirmation** | Web / DM Pending Human Confirmation | Drafts the external customer response plus compensation/ETA suggestions, entering `requires_action` for CSM review | Only designated approvers can view full context and sign off |
| **5. Knowledge Compounding** | `kb-article` Skill + Fxiaoke CRM MCP | Once closed, generates a standard FAQ entry and prepares the CRM customer follow-up card | Immutable Skill versions keep FAQ structure consistent |

## 3 Critical Implementation Details

1. **Channel identities are never mixed**: Feishu `open_id`, DingTalk member IDs, verified WeCom `callback ID`s, and Web accounts each carry channel provenance and an `identity_epoch`. Rotating any bot's credentials automatically invalidates legacy authorizations, preventing cross-tenant identity mix-ups.
2. **Respect current inbound attachment boundaries**: Rich text, mixed text/image layouts, and quoted text across Feishu (Lark), DingTalk, and WeCom preserve original ordering, while **standalone inbound images and voice messages are currently skipped with placeholders**. When analyzing full error spreadsheets or screen-recording videos, upload files in **Web DM** or **DingTalk DM**.
3. **Use the Web workbench as mission control**: Regardless of which IM group spawned a request, admins and authorized teammates can track end-to-end execution across KIKO's Web workbench (**Tasks / WorkItem Board / Pending Human Confirmation**) instead of digging through three separate chat apps.

For step-by-step setup and permission diagnostics, read the official guide: [IM Channel Integration: Feishu (Lark), DingTalk & WeCom](/en/docs/im-channels/).
