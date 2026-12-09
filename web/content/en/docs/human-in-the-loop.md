---
title: "Human-in-the-Loop Approvals & WorkItem Handoffs"
seoTitle: "Human-in-the-Loop Approval Governance & WorkItem Handoffs Guide"
description: "Deep dive into KIKO (Kikoteam, kikoteam.com)'s built-in human-in-the-loop approval inbox, requires_action pause-and-resume lifecycle, and cross-employee WorkItem collaboration board."
directAnswer: "When an AI employee reaches a high-risk action or key business decision, KIKO (Kikoteam, kikoteam.com)'s native human-in-the-loop mechanism pauses the task safely in requires_action and shows full context and options only to the designated approver. Once answered, the task resumes in place on the original Task and Session, with each request accepting exactly one effective reply."
category: governance
order: 1
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: human-in-the-loop
tags: ["Human-in-the-Loop", "HITL", "Approval Governance", "Handoff", "WorkItem"]
keywords: ["human-in-the-loop", "AI approval workflow", "requires_action", "AI employee handoff", "enterprise agent governance"]
related:
  - /en/docs/security-governance/
  - /en/docs/automation-triggers/
  - /en/blog/human-in-the-loop-approval-governance/
faq:
  - q: "Can everyone in a workspace view and click Approve on my pending requests?"
    a: "No. Only the designated Web approver or members with read permission on the source task can view the full background context, attachments, and submit a reply. Other workspace members see only a minimal summary such as status."
  - q: "After a human approves a request, does the AI employee restart the task from scratch?"
    a: "No. Once the reply takes effect, the system appends a new Input to the existing Task and Session. agent-engine reloads the original session history and continues the next Turn, preserving all prior context and working-directory artifacts."
  - q: "When multiple AI employees hand off work, can the downstream employee read the upstream employee's private chat history?"
    a: "No. Cross-employee handoffs pass only explicit goals, progress summaries, and pinned file versions via WorkItem and Assignment. Downstream employees run inside their own isolated Task, Session, model configuration, and CapabilityPackage permissions."
---

When enterprises adopt **AI digital workers**, the top concern is rarely whether the model is smart enough — it is **whether teams can trust it to modify data, message customers, issue refunds, or trigger production changes**. **KIKO (Kikoteam, `kikoteam.com`)** builds two native governance primitives directly into the platform runtime: **Human-in-the-loop approvals** and **cross-employee WorkItem handoffs**.

## 1. The 4-Step Human-in-the-Loop Workflow

```mermaid
flowchart LR
    T1["Background Task Running"] -->|"Hits high-risk / decision gate"| PAUSE["Request Approval & Pause (requires_action)"]
    PAUSE -->|"Top-bar badge + DM alert"| HUMAN["Designated Approver Reviews Context / Options / Diff"]
    HUMAN -->|"Approve / Pick Option / Add Notes"| RESUME["Resume In Place on Original Task/Session"]
```

1. **Request approval and pause safely**: The AI employee invokes the built-in human-confirmation tool, names a workspace member as the **approver**, and attaches a summary, background context (such as data diffs, change lists, or draft copy), and candidate options. The task `Session` transitions cleanly to `requires_action` and stops — never proceeding without authorization.
2. **Multi-channel alerts & strict visibility**:
   - A persistent badge in the workbench top bar shows open pending approvals and links straight to **Tasks → Human Approvals**;
   - When channel notifications are enabled, KIKO sends a persistent DM reminder to the designated approver;
   - **Access isolation**: Only the designated approver or members with read permission on the source task can view full details and reply; everyone else sees only minimal summary metadata such as status.
3. **Structured reply & single-use finality**: Approvers reply directly in the Web workbench or via DM (selecting a numbered option, supplying edits, or asking for clarification). **Each confirmation request accepts exactly one effective reply**, and confirmation receipts cannot be retracted like ordinary queued inputs — keeping the audit trail intact.
4. **Resume in place**: Once applied, the system writes a new `Input` onto the original `Task` and `Session`, and `agent-engine` restores context to continue the next `Turn`.

## 2. Recommended High-Risk Approval Gates

| Business Domain | Actions to Gate | Context to Include on the Approval Card |
| :--- | :--- | :--- |
| **E-Commerce Ops / Support** | Live listing publish, price edits, stock changes, refunds, reshipments, cash compensation | Product/order ID, before/after diff, policy citation, and estimated amount |
| **Engineering & SRE** | Production rollback, service restart, rate-limiting, closing public Issues, broadcast incident alerts | Blast radius, root-cause evidence, rollback steps, and mitigation plan |
| **Content & Multimodal** | Batch image runs (≥4 images), text-to-video generation, WeChat Official Account publishing, cross-group `@` follow-ups | Storyboard/draft preview, estimated credit usage, and target group chat |
| **Finance / HR / Legal** | Ledger adjustments/write-offs, expense rejections, interview invites/rejections, final contract sign-off & stamping | Variance breakdown table, redline clause annotations, and source citations |

## 3. Multi-Employee Relay: WorkItem Board & Handoffs

When a complex workflow spans multiple roles — for example, **Engineering Delivery Assistant** drafting a change summary → **Compliance/QA Reviewer** checking risks → **Content Operations Editor** writing release notes:

- **Explicit handoff ticket (`Assignment`)**: An upstream employee initiates a handoff inside a task, creating or advancing a **WorkItem (`WorkItem`)** that bundles only stage goals, progress notes, and approved **pinned file versions** for the downstream employee;
- **Credential & session isolation**: The downstream employee executes inside its own `Task`, `Session`, model configuration, and CapabilityPackage grants — never reading the upstream employee's private conversations or plugin credentials;
- **Task & collaboration center**: The left **Tasks** sidebar exposes four coordinated views — **Task Records**, **WorkItem Board**, **Pending Approvals**, and **TaskSpace** — for end-to-end traceability across handoffs, milestones, and sign-offs.
