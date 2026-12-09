---
title: "Changelog"
seoTitle: "Changelog: KIKO (kikoteam.com) Releases & Product Milestones"
description: "Track recent core product iterations, official MCP plugin and AI Employee Marketplace template releases, and documentation/blog infrastructure updates for KIKO (Kikoteam, kikoteam.com)."
directAnswer: "This page lists public release milestones for KIKO (Kikoteam, kikoteam.com) in reverse chronological order, including the official docs and blog launch, 4 curated e-commerce role templates, the WeChat Official Account draft plugin, the unified task & collaboration center, and managed model credits."
category: deployment
order: 3
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: changelog
tags: ["Changelog", "Releases", "Product Updates"]
keywords: ["KIKO changelog", "Kikoteam release notes", "AI employee updates"]
related:
  - /en/docs/overview/
  - /en/docs/employee-market/
  - /en/docs/skills-and-mcp/
faq:
  - q: "Where can I inspect granular source code commit history?"
    a: "Complete open-source commit history and Release notes are hosted at https://github.com/unrealm-ai/kikoteam. Feature requests and bug reports are welcome via GitHub Issues."
---

This page tracks key milestones in **KIKO (Kikoteam, `kikoteam.com`)** for workspace users and self-hosted operators. For commit-level source changes, see the [GitHub repository history](https://github.com/unrealm-ai/kikoteam).

## 2026-12

- **Public Documentation Center & Blog Launch (`/docs/`, `/blog/`, `/en/docs/`, `/en/blog/`)**
  - Shipped a zero-JS-dependency statically prerendered docs and blog site covering quickstart, core concepts, template marketplace, IM long-lived connections, Skills/MCP, human-in-the-loop governance, and production deployment;
  - Every public page automatically publishes a plain-text `.md` mirror, standard JSON-LD (`TechArticle`, `HowTo`, `BlogPosting`, `FAQPage`, `BreadcrumbList`), `hreflang` links, RSS 2.0 feeds, and auto-updated `sitemap.xml`, `llms.txt`, and `llms-full.txt`.
- **SEO / GEO / AEO Technical Foundation**
  - Added `robots.txt`, social Open Graph cards (`1200×630`), and unified entity disambiguation schema; eliminated Soft 404 responses on the backend so unknown routes return genuine HTTP `404`.
- **4 New E-Commerce Official Templates on KIKO Cloud Marketplace (7 → 11)**
  - Published `EC-01 E-Commerce Designer`, `EC-02 E-Commerce Operations Engineer`, `EC-03 E-Commerce Growth Engineer`, and `EC-04 E-Commerce Support Specialist`, each with clear deliverables and built-in HITL approval boundaries.
- **WeChat Official Account Draft Plugin & External Agent MCP**
  - Added WeChat Official Account draft-box integration to the official plugin catalog, supporting multi-account binding per CapabilityPackage and unified management of private social accounts;
  - Added workspace MCP access endpoints for external agents;
  - Added real-time sub-session activity display to conversation task cards.

## 2026-11

- **Task & Collaboration Center Upgrade (2026-11-20)**
  - Consolidated the left **Tasks** navigation into four views: **Task Records**, **WorkItem Board**, **Pending Approvals**, and **TaskSpace**; hardened human-approval access isolation so only the designated approver or members with read access to the source task can view full details and submit replies.
- **AI Employee Marketplace & Official Model Credits (2026-11-18)**
  - Launched **AI Employee Marketplace** as the default workspace entry point, supporting a 3-step creation wizard across official curated templates and workspace templates;
  - Introduced the platform-hosted model proxy (`modelproxy`) and unified credit billing;
  - Completed the unified member/group selector (`PlatformIdentityPicker`), unified employee usage configuration (`usage-config`), TaskSpace directory authorization, and safe target-group resolution for automation triggers.
- **Fixed Web DMs & Reliable SSE Event Streams (2026-11-17)**
  - Launched sequence-numbered reliable SSE stream resumption with ordered message and tool snapshot merging, enabling non-blocking foreground chat during background task runs, along with 6 task delegation card types and safe Markdown rendering.
