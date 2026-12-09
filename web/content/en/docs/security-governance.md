---
title: "Security, Permissions & Enterprise Governance"
seoTitle: "Security & Governance: RBAC, Scoped Capabilities, Encryption & SSRF"
description: "Comprehensive overview of the security architecture in KIKO (Kikoteam, kikoteam.com): workspace RBAC, scenario-scoped authorization, encrypted secret storage, channel identity verification, share-link leak protection, and MCP private-network allowlists."
directAnswer: "KIKO (Kikoteam, kikoteam.com) centralizes every authorization decision inside the Backend server: three-tier workspace RBAC (owner/admin/member), version-pinned CapabilityPackages scoped across DM/group/trigger, encrypted non-echoed credentials, HttpOnly Cookie + CSRF protection, no-referrer protection on invite/task links, and explicit CIDR allowlists for private-network MCP endpoints."
category: governance
order: 2
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: security-governance
tags: ["Security", "Permissions", "RBAC", "Governance", "Privacy"]
keywords: ["AI employee security", "enterprise AI access control", "digital worker compliance", "KIKO security architecture", "MCP security"]
related:
  - /en/docs/human-in-the-loop/
  - /en/docs/im-channels/
  - /en/docs/self-hosted-deployment/
faq:
  - q: "Can regular workspace members view or export model API keys and plugin secrets?"
    a: "No. Not only are members restricted to read-only access on configuration pages, even owners and admins cannot view plaintext secrets via API or UI once saved (for models, SMTP, OAuth, or MCP). All secrets are encrypted at rest in the database with KIKO_AUTH_SECRET."
  - q: "Why does KIKO enforce Referrer-Policy: no-referrer globally by default?"
    a: "Anonymous task detail links (/tasks/<token>) and workspace invite links (/invite/<token>) can carry sensitive bearer tokens. Keeping Referrer-Policy: no-referrer, Cache-Control: no-store, and X-Robots-Tag: noindex, nofollow, noarchive prevents tokens from leaking through outbound Referer headers or search engine indexing."
  - q: "How do enterprises prevent internal MCP configurations from being abused for SSRF port scanning?"
    a: "Self-hosted deployments block private-network addresses by default. Operators can permit specific trusted private subnets via KIKO_MCP_PRIVATE_CIDRS, while loopback and link-local addresses are permanently blocked and never permitted."
---

Built for production enterprise teams, **KIKO (Kikoteam, `kikoteam.com`)** enforces four security engineering principles: **default deny, least privilege, server-side enforcement, and honest status reporting**. The frontend renders only actions permitted by server responses, while `backend` enforces all authentication, authorization, and boundary checks before execution.

## 1. Authentication & Role-Based Access Control (RBAC)

| Scope | Role | Core Permissions |
| :--- | :--- | :--- |
| **Instance** | `is_platform_admin` (Platform Admin) | Manages official templates, official hosted models & credits, SMTP mail & registration policy, GitHub plugin OAuth, public landing pages, and user platform roles |
| **Workspace** | `owner` / `admin` | Manages workspace settings, member invites & activation, shared model pool, Skill/MCP libraries, AI employee configs, CapabilityPackage grants, IM channel bindings, and triggers |
| **Workspace** | `member` | Chats with authorized AI employees, delegates tasks, inspects own or authorized task records & artifacts, and answers assigned human-in-the-loop approvals; configuration views are read-only |

- **Session model**: Real deployments use **HttpOnly Cookies** (with `Secure` enabled automatically over HTTPS) and never store session bearer tokens in `localStorage`. All write operations validate a **CSRF protection header**.
- **Optimistic concurrency control (CAS)**: Workspace settings, member roles, model profiles, employee configs, usage scopes, and landing pages carry a resource `version` to prevent concurrent edits from silently overwriting one another.

## 2. Four-Layer Independent Authorization Matrix

Every cross-channel tool invocation in KIKO must clear **4 independent gates**:

1. **Employee usage scope**: The member, department, or group must match the employee's **Unified Usage Config** allowlist and must not hit any denylist rule (**deny takes precedence**);
2. **CapabilityPackage scenario scope**: The CapabilityPackage must allow the originating context (`DM`, `group chat`, or `trigger`);
3. **Tool operation subset**: The requested MCP tool must belong to the operation list explicitly selected inside that CapabilityPackage;
4. **Group history sharing policy**: If reading context from another group, the request must match an explicitly configured interconnected project group or one-way sync policy.

> [!NOTE]
> **External identity epoch binding**: Every IM external principal records both `binding_id` and `identity_epoch`. When a bot credential is rotated or rebound, references from the prior epoch expire automatically. Unresolved legacy IDs remain visible in the UI for explicit admin cleanup and are never silently remapped by display name.

## 3. Credential & Secret Protection

- **Encrypted at rest, never echoed**: LLM API keys, MCP plugin secrets, IM bot secrets, SMTP passwords, and OAuth client secrets are encrypted using a high-entropy `KIKO_AUTH_SECRET` (≥32 bytes). Leaving a secret field blank on edit retains the existing ciphertext; changing the target URL or protocol forces re-testing and credential replacement so an existing secret is never inadvertently sent to a new host.
- **One-time Webhook secrets**: When creating an external event trigger, the generated secret is shown once in browser memory and cleared immediately when the dialog closes.
- **Tamper-resistant model probe receipts**: Before saving a model profile, `backend` runs a live connectivity probe and issues a short-lived receipt. Editing the endpoint or credentials invalidates the receipt, and the server re-verifies it on save.

## 4. Link & Network Boundary Protections

| Protected Surface | Built-In Platform Controls | Deployment-Side Recommendations |
| :--- | :--- | :--- |
| `/tasks/<token>` task share links | `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, `X-Robots-Tag: noindex, nofollow, noarchive` | Disable raw URI logging for this path in Nginx/CDN/WAF (see [Self-Hosted Deployment Guide](/en/docs/self-hosted-deployment/)) |
| `/invite/<token>` workspace invites | Stripped from the address bar immediately on read, kept in page memory only, never written to Storage or logs, plus the security headers above | Avoid logging full invite URLs in reverse-proxy access logs |
| Internal collaboration & internal MCP paths | Accepts only internal `KIKO_ENGINE_TOKEN` / `KIKO_HUB_TOKEN` requests | Return HTTP `403` at the public reverse proxy for `/api/internal/v1/` and all 6 internal `/mcp/*` prefixes |
| Remote MCP outbound requests | Blocks private networks by default; permanently denies loopback and link-local addresses | To reach internal corporate MCP servers, list exact CIDRs in `KIKO_MCP_PRIVATE_CIDRS` |
| Markdown rendering | Disables raw HTML in both chat and static docs, blocks `javascript:` and `data:` URIs, isolates external links in new tabs | — |
