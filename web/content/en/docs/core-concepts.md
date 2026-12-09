---
title: "Core Concepts & Object Model"
seoTitle: "Core Concepts: Agent, CapabilityPackage, Conversation, Task & TaskSpace"
description: "A structured guide to the core domain objects in KIKO (Kikoteam, kikoteam.com): Agent, CapabilityPackage, Skill, MCP Plugin, Conversation, Task, WorkItem, and TaskSpace."
directAnswer: "In KIKO (Kikoteam, kikoteam.com), AI employees (Agents) never bind loose tools directly; they attach version-pinned CapabilityPackages that bundle Skills and MCP plugins with per-scenario authorization. At runtime, one foreground Conversation delegates multiple isolated background Tasks in parallel, while cross-employee handoffs run through WorkItems and TaskSpaces."
category: getting-started
order: 3
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: core-concepts
tags: ["Core Concepts", "Architecture", "CapabilityPackage", "TaskSpace"]
keywords: ["KIKO core concepts", "AI employee architecture", "CapabilityPackage", "TaskSpace", "WorkItem"]
related:
  - /en/docs/overview/
  - /en/docs/skills-and-mcp/
  - /en/docs/human-in-the-loop/
faq:
  - q: "Does stopping the foreground Conversation also stop running background Tasks?"
    a: "No. The main Conversation and each background Task run in separate isolated Sessions. Stopping the foreground chat does not interrupt active background tasks, and stopping or archiving a task affects only that task."
  - q: "Why does KIKO introduce CapabilityPackage instead of toggling tools directly on an employee?"
    a: "CapabilityPackage solves both version stability and least-privilege access. Skills and MCP definitions added to a package are pinned to immutable versions so upstream edits never break production roles silently, and each package scopes who can invoke its tool subset independently across DMs, group chats, and triggers."
  - q: "Why is there no \"New Chat\" button in an AI employee's Web DM?"
    a: "In KIKO, each (workspace, member, AI employee) tuple shares one persistent Web DM Conversation, mirroring a continuous working relationship with a real colleague. Longer multi-step jobs are split into individual trackable, archivable background Tasks."
---

Understanding the **8 core objects** in **KIKO (Kikoteam, `kikoteam.com`)** lets you structure AI digital workers like a real department — with clear role boundaries, least-privilege tool access, and auditable handoffs.

## 1. Configuration Layer: Defining an AI Employee

```mermaid
flowchart LR
    Agent["AI Employee (Agent)"] --> Model["Model Config (ModelProfile)"]
    Agent --> Prompt["Role Instructions (systemPrompt)"]
    Agent --> Scope["Employee-Level Usage Scope"]
    Agent --> PkgA["CapabilityPackage A (e.g. Daily Reports)"]
    Agent --> PkgB["CapabilityPackage B (e.g. Release Ops)"]

    PkgA --> Skill1["Skill (Version-Pinned Dir)"]
    PkgA --> Plugin1["MCP Plugin + Allowed Tool Subset"]
    PkgA --> PkgScope["Scenario Scope: DM / Group / Trigger"]

    Agent --> Auth["Plugin Account Auth (PluginAuth)"]
    Plugin1 -.->|"Shared account across packages"| Auth
```

| Object | Description | Key Characteristics |
| :--- | :--- | :--- |
| **Workspace** | Organization and data isolation boundary | Three member roles (`owner` / `admin` / `member`); owns models, employees, tasks, and templates |
| **Agent (AI Employee)** | Role-based collaborative teammate | Holds name, avatar, role instructions, model reference, and channel bindings; every save increments a traceable `config_version` |
| **ModelProfile** | Workspace-shared LLM endpoint | Supports `Chat Completions`, `Responses`, and `Anthropic Messages`; requires a passing live probe receipt before saving |
| **CapabilityPackage** | Atomic unit of capability and authorization | Bundles version-pinned Skills and MCP tool subsets with independent **DM / group chat / trigger** scopes |
| **Skill** | Standardized SOP directory | Uses `SKILL.md` as its entrypoint, optionally with `scripts/`, `templates/`, and `references/`; stored in immutable versions |
| **MCP Plugin** | External business system connector | Connects over remote HTTP/HTTPS MCP; supports `none`, API Key/Bearer, and OAuth 2.0 |

> [!NOTE]
> **Shared account, independent tool scopes**: If two CapabilityPackages on the same AI employee both attach the GitHub MCP plugin, they reuse one account credential (`PluginAuth`), while Package A may allow only read-only PR lookups and Package B permits creating Issues inside a designated release group.

## 2. Runtime Layer: Parallel Conversations & Tasks

| Object | Description | Lifecycle Boundary |
| :--- | :--- | :--- |
| **Conversation** | Continuous chat thread with an employee | One fixed Web DM per workspace, member, and employee; group chats and Feishu (Lark) threads keep isolated contexts |
| **Task** | Independent multi-step background unit | Bound to its own `Session`; supports progress cards, follow-up inputs, stop, archive, and immutable artifact downloads |
| **HumanRequest** | Human-in-the-loop approval gate | Moves the task into `requires_action` and pauses safely; after the approver responds, execution **resumes in place on the original Task/Session** |
| **WorkItem** | Cross-employee handoff ticket | Packages goals, progress notes, and approved pinned files into an `Assignment` for a downstream employee — **without sharing private sessions or credentials** |
| **TaskSpace** | Working directory isolated by business key | Explicit `Grant` permissions control which AI employees may run tasks within the same business-key workspace |

## 3. Real-Time Streams & Status Semantics

The KIKO frontend subscribes to reliable same-origin **SSE (Server-Sent Events)** streams and merges message and tool snapshots in strict sequence order, following three anti-misleading principles:

1. **Accepted ≠ Completed**: Accepting a Webhook trigger, issuing a stop command, or ending a single `Turn` is never presented as business task completion;
2. **Execution result ≠ Channel delivery**: When a background task finishes generating a report but posting to an IM group temporarily fails, both states are shown separately and the artifacts remain downloadable in the task center;
3. **Config saved ≠ Connection online**: Channel cards display **Config saved**, **Credentials verified**, **Connection online**, and the latest genuine send/receive timestamps independently.
