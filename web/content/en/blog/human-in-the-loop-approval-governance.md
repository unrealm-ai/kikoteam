---
title: "Why Teams Hesitate to Give AI High Privileges: Inside Human-in-the-Loop Approvals"
seoTitle: "Human-in-the-Loop Architecture: Enterprise AI Employee Approval Governance"
description: "Explore the trust gap blocking enterprise AI agent adoption, and see how KIKO (Kikoteam, kikoteam.com) delivers controlled autonomy via the requires_action state machine, single-use receipts, and layered permission isolation."
directAnswer: "Telling an LLM in a prompt to \"ask before acting\" is not a security control. Production-grade human-in-the-loop (HITL) governance requires a platform-level state machine: in KIKO (Kikoteam, kikoteam.com), high-risk steps pause cleanly in a requires_action state where only designated approvers can inspect full details and respond, resuming execution in place on the same Task and Session."
category: architecture
order: 7
diagram: hitl-flow
publishedAt: "2026-12-06"
updatedAt: "2026-12-06"
translationKey: human-in-the-loop-approval-governance
tags: ["Human-in-the-loop", "Approvals", "Security Governance", "Architecture"]
keywords: ["human-in-the-loop AI", "AI agent approval workflow", "requires_action state machine", "enterprise AI digital employee security", "pending human confirmation", "KIKO", "Kikoteam"]
related:
  - /en/docs/human-in-the-loop/
  - /en/docs/security-governance/
  - /en/blog/enterprise-ai-employee-platform-guide/
faq:
  - q: "Why isn't adding \"always ask me before sending messages\" to the System Prompt safe enough?"
    a: "In plain text chat, models can skip confirmation due to long-context drift, ambiguous phrasing, or parallel multi-step tool calls. Chat bubbles also lack formal approver authorization checks, irrevocable audit records, and multi-channel inbox alerts. Platform-level HITL turns approval into a server-enforced state machine and dedicated inbox."
  - q: "Do human approval gates slow AI employees down and erase automation gains?"
    a: "No. Tiered authorization delegates the 80%–90% time-consuming read-only work (gathering context, reconciling tables, drafting proposals, summarizing diffs) to run automatically in the background, gating only the final 10% irreversible decisions (publishing, external messaging, mutating records, spending money). Humans shift from working two hours to reviewing and approving in 30 seconds."
  - q: "If an approver takes hours to respond, will the task time out and lose progress?"
    a: "No context is lost. Once a task enters requires_action, it pauses cleanly with state persisted in PostgreSQL and the workspace storage volume. When the approver later replies via Web or DM, the platform loads full history and resumes in place on the original Task and Session."
---

When speaking with engineering leaders deploying **AI digital employees**, one dilemma comes up over and over:

> **"Without write permissions, AI is just a copywriting toy. With write permissions, I can't sleep at night."**

This is the **trust gap** of enterprise AI adoption. Closing it does not mean assuming models will become 100% infallible. It means encoding the pattern real organizations have relied on for centuries — **tiered authorization plus explicit sign-off** — directly into platform architecture.

## Classify Actions into 3 Risk Tiers Instead of All-or-Nothing

| Risk Tier | Representative Actions | Recommended Policy |
| :--- | :--- | :--- |
| **L1 · Read-Only & Drafts** | Market lookups, reading PR diffs, merging/validating Excel files, summarizing support feedback, generating reports or draft sheets | **Allow automatically via parallel background tasks** |
| **L2 · Reversible Internal Work** | Creating internal drafts, updating staging labels, saving initial knowledge-base entries | **Scope per Capability Package** (restricted to allowlisted groups/members) |
| **L3 · Irreversible / External / Financial / High-Cost** | Live store listing or price edits, refunds/payouts, production rollbacks, sending external customer messages, batch image/video generation | **Mandatory pause via Pending Human Confirmation** |

## 5 Engineering Details Behind KIKO's Pending Human Confirmation

In **KIKO (Kikoteam, `kikoteam.com`)**, human approval is not a casual chat message — it is a formal protocol spanning `agent-engine`, `backend`, and the Web workbench:

1. **Explicit paused state (`requires_action`)**: When a background task invokes the internal `human-confirmations` MCP (Model Context Protocol) tool, its `Session` transitions cleanly into a waiting state, carrying a structured question, supporting context, and proposed options.
2. **Dedicated inbox & direct alerts**: A persistent top-bar badge surfaces unresolved confirmations across the workspace (`Tasks → Pending Human Confirmation`), paired with direct-message channel reminders to designated approvers so sign-off requests never vanish inside noisy group chats.
3. **Least-privilege visibility**: **Only designated approvers (or members with read access to the source task) can view full request details and submit a decision.** Other workspace members see only a minimal status summary, preventing lateral exposure of payroll, customer pricing, or complaint payout details.
4. **Single-use, irrevocable receipts**: Each confirmation accepts exactly one binding response. Unlike ordinary queued chat inputs, **confirmation receipts cannot be withdrawn**, preserving a clean audit trail of who approved what and when.
5. **In-place resume without context loss**: Once accepted, the system submits a new `Input` to the original `Task` and `Session`, reloading prior history to continue the next `Turn` — no re-pasting dozens of background messages.

## Pair Approvals with Capability Packages & Version Pinning

Human confirmation alone is only one layer. Combine it with two structural guardrails (see [Security, Permissions & Enterprise Governance](/en/docs/security-governance/)):

- **Tool subset pruning**: If a Support FAQ Curator has no reason to delete documents, leave the `delete` tool unchecked in its Capability Package. **A model can never accidentally invoke a tool that does not exist in its runtime scope.**
- **Pinned version upgrades**: Skills and MCP definitions lock their versions when bound into a Capability Package, preventing upstream edits or newly added high-risk tool parameters from silently changing production roles.

Once you establish **AI executes 90% of the legwork + platform enforces hard boundaries + humans make the final 10% call**, teams can trust AI digital employees with real operational work.
