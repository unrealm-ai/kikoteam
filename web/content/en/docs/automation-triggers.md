---
title: "Automation Triggers: Scheduled Tasks & Webhooks"
seoTitle: "Automation Triggers Guide: Cron Schedules, Reminders & Webhooks"
description: "Learn how to configure Cron schedules, one-time reminders, GitHub/GitLab and generic event Webhooks in KIKO (Kikoteam, kikoteam.com), along with idempotent deduplication and scoped authorization."
directAnswer: "KIKO (Kikoteam, kikoteam.com) supports Cron schedules, fixed reminders, and external Webhooks (generic events, GitHub Issues, and GitLab signing tokens) to launch background AI employee tasks and deliver results to designated group chats. event-hub holds a PostgreSQL lock to guarantee exactly-once per-period firing, and inbound events are automatically deduplicated by stable event ID."
category: channels
order: 2
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: automation-triggers
tags: ["Automation", "Cron", "Webhook", "GitHub", "GitLab"]
keywords: ["AI employee scheduled tasks", "Webhook trigger agent", "GitHub event automation", "KIKO triggers"]
related:
  - /en/docs/im-channels/
  - /en/docs/human-in-the-loop/
  - /en/docs/core-concepts/
faq:
  - q: "Do scheduled tasks missed during a restart or outage run in a burst afterward?"
    a: "No. event-hub holds a session-level PostgreSQL Advisory Lock to coordinate scheduling, guaranteeing that each period fires strictly once across rolling restarts. Historical schedules that expired during downtime are skipped automatically so alerts or daily digests never flood your channels."
  - q: "Where can I view an external Webhook secret, and can I retrieve it later?"
    a: "When you create or rotate a trigger credential, the secret is displayed once in browser memory with a copy button and cleared as soon as the dialog closes. The server never echoes plaintext secrets afterward. If lost, revoke the old credential and issue a new one."
  - q: "Can tasks launched by a trigger call every plugin assigned to an AI employee?"
    a: "No. Each CapabilityPackage must explicitly declare which trigger IDs are allowed to invoke it (supporting allowlists and denylists, with deny taking precedence). Unapproved CapabilityPackages are blocked during automated task runs."
---

Beyond manual `@` delegation in chat, **KIKO (Kikoteam, `kikoteam.com`)** lets you configure **Automation Tasks (Triggers)** so AI employees work proactively on a schedule or in response to external business events — such as publishing a daily A-share market close brief, compiling a Friday engineering digest, or triaging new GitHub and GitLab Issues.

## Supported Trigger Types

Open **AI Employees → select an employee → Automation Tasks** to configure triggers:

| Type | Typical Use Cases | Key Configuration Fields | Idempotency & Security Guarantees |
| :--- | :--- | :--- | :--- |
| **Cron Scheduled Task** | Daily market close briefs, morning operations digests, weekly audits | Schedule expression, explicit **IANA timezone** (e.g. `Asia/Shanghai`), business key mode (empty / fixed / calendar period: minute, hour, day, Monday-start week, month, or year), prompt, target result group | Active-standby `event-hub` lock guarantees once-per-period firing; expired runs during downtime are skipped |
| **Fixed Reminder** | Milestone follow-ups, recurring meeting reminders, deadline nudges | Fixed trigger timestamp, timezone, required target notification group | Delivery status and task execution status are recorded separately |
| **Inbound External Event (Webhook)** | GitHub Issues/PRs, GitLab events, monitoring alerts, CRM updates | Callback URL `POST /api/triggers/events/{trigger_id}`, signature / one-time credential, handling prompt, optional result group | Signature verification + rate limiting + **automatic idempotent deduplication by stable event ID** |

> [!TIP]
> **GitLab Signing Mode**: Newly created GitLab signing triggers start in the **paused** state by default so administrators can copy the callback URL, configure the GitLab Signing Token, and then enable the trigger with one click.

## Safe Resolution of Target Notification Groups

When selecting a group chat to receive results, the UI loads candidates via a paginated endpoint protected by signed cursors (covering Web groups the employee belongs to and trusted observed IM groups; Feishu (Lark) also supports explicit live joined-group lookup, with a 5-minute candidate TTL).

- Once a candidate group is selected, the server resolves and returns an internal `conversation_id` — the frontend **never constructs third-party group IDs directly**;
- Groups with identical names display their channel badge, candidate ID, and observation source to prevent posting to the wrong chat;
- Administrators do not need to be members of a Web group to set it as a notification target, and configuring it does not grant them permission to read that group's messages.

## Least-Privilege Authorization Checklist

Before enabling an automated trigger, review these four checks:

1. **CapabilityPackage trigger scope**: Under the employee's **Capability Packages & Authorization**, grant that `trigger_id` access only to required tools (for example, read-only queries with unattended writes disabled).
2. **TaskSpace business key**: If scheduled runs within the same week or month should reuse one working directory, choose the matching calendar-period business key.
3. **Human approval on high-risk steps**: If an automated task can send external messages, change prices, or modify production settings, require it in the role instructions to request [Human-in-the-loop approval](/en/docs/human-in-the-loop/) first.
4. **Separate acceptance, execution, and delivery states**: Trigger logs track **event accepted**, **task execution status**, and **group delivery receipt** independently. Even if a transient network error breaks group delivery, you can still download the complete artifacts from the task center.
