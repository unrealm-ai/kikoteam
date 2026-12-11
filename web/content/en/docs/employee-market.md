---
title: "AI Employee Marketplace & Official Templates"
seoTitle: "AI Employee Marketplace: Official Role Templates & Custom Spec"
description: "Browse the official curated templates in the KIKO (Kikoteam, kikoteam.com) AI Employee Marketplace (7 built-in open-source roles + 4 cloud e-commerce roles), category/industry filters, and the 12-field custom template specification."
directAnswer: "The KIKO (Kikoteam, kikoteam.com) AI Employee Marketplace offers both Official Templates and Workspace Templates. The open-source repository ships with 7 core role templates, while KIKO Cloud expands the catalog to 11 official curated templates (adding E-Commerce Designer, Operations Engineer, Growth Engineer, and Support Specialist), all launchable via a 3-step wizard."
category: marketplace
order: 1
updatedAt: "2026-12-11"
publishedAt: "2026-12-06"
translationKey: employee-market
tags: ["AI Employee Marketplace", "Role Templates", "E-Commerce AI Employees", "Template Spec"]
keywords: ["AI employee templates", "digital worker roles", "AI business data analyst", "AI engineering delivery assistant", "e-commerce AI employee"]
related:
  - /en/docs/quickstart/
  - /en/docs/skills-and-mcp/
  - /en/blog/ai-employee-workflow-cases/
faq:
  - q: "Why does the open-source self-hosted edition include 7 templates while KIKO Cloud has 11?"
    a: "The open-source template-catalog seeds 7 cross-industry foundational templates by default. The hosted kikoteam.com marketplace continuously incubates and publishes vertical role templates — starting with 4 official e-commerce templates in December 2026 for a total of 11."
  - q: "Can I customize an AI employee's instructions and tools after creating it from a template?"
    a: "Yes. During creation, preset CapabilityPackages are previewed read-only and cloned cleanly onto your new employee. Afterward, the employee is decoupled from the template, so workspace owners and admins can edit role instructions, swap models, add or remove CapabilityPackages, and bind IM channels at any time."
  - q: "How do I share a well-tuned AI employee with other workspace members?"
    a: "Open AI Employee Marketplace -> Workspace Templates to package a proven employee as a standardized template (with {{parameter}} placeholders). Template copies never include private external account credentials or channel identity mappings, keeping reuse safe."
---

The **AI Employee Marketplace** is the default landing page after signing into **KIKO (Kikoteam, `kikoteam.com`)**. It turns proven operational SOPs into one-click reusable templates so teams do not have to draft prompts and wire tools from scratch.

Templates are organized by a two-level **Industry → Role Focus** taxonomy (6 core industries: `E-Commerce`, `Software Dev`, `Content & Marketing`, `Enterprise Services`, `Finance & Research`, `General Office`, plus 3 extended industries: `Manufacturing`, `Healthcare`, `Education`, such as `E-Commerce - Visual Design`, `E-Commerce - Operations`, and `Software Dev - Full-Stack Engineer`) together with a **controlled multi-dimensional tag library** spanning 3 dimensions (`Capabilities`, `Collaboration`, `Tools & Readiness`; 2–5 tags per template across at least 2 dimensions on publish, with OR within a dimension and AND across dimensions).

## 1. Seven Core Official Templates (Cloud + Open-Source Built-In)

| Role Name | Industry - Focus | Core Responsibilities | Primary Deliverables | Typical Preset Capabilities |
| :--- | :--- | :--- | :--- | :--- |
| **Business Data Analyst** | E-Commerce - Growth & Analytics | Excel merging, formula validation, payment reconciliation, and editable business briefings | SKU breakdowns, KPI summaries, morning standup takeaways | `Excel Merge & Formula Check` (`minimax-xlsx`), `Ledger Reconciliation` (`reconciliation`) |
| **Market Briefing Analyst** | Finance & Research - Market Briefings | Compiles A-share index and watchlist briefs from live data for the latest trading day | Briefings with trading date, timestamp, and data sources | `A-Share Market Close Brief` (`market-close`), `A-Share Quick Quote`, `10jqka A-Share Market Data` |
| **Meeting Follow-Up Specialist** | General Office - Meeting & Collaboration | Extracts decisions, due dates, and owners from notes/to-dos with citations to source text | Decision log, action-item table, unassigned tasks | Core delivery CapabilityPackage |
| **Content Operations Editor** | Content & Marketing - Content Operations | Competitive comparisons from public sources, drafts for WeChat/WeCom/email, and short video edits | Group announcements, WeChat intros, copy variants, MP4 cuts | `Multi-Channel Content Draft` (`draft-content`), `Competitive & Industry Brief` (`competitive-brief`), `Video Editing & Assembly` (`video-editing`) |
| **Customer Follow-Up Assistant** | Enterprise Services - Sales & Follow-up | Prepares account follow-up briefs, flags stalled deals, and plans visit routes | Account cards, draft messages, open verification items | `Fxiaoke CRM` (纷享销客 CRM), `Amap` (Gaode Maps) |
| **User Feedback Analyst** | Software Dev - Product & Research | Synthesizes recurring issues from support logs and turns solved cases into standard FAQs | Evidence table, clustered themes, interview guides | `User Feedback Synthesis` (`synthesize-research`), `Support FAQ Authoring` (`kb-article`) |
| **Engineering Delivery Assistant** | Software Dev - Release & Delivery | Generates PR reviews, risk lists, and weekly release reports from diffs and test output | Change summary, test coverage table, handoff checklist | `GitHub PR Review` (`code-review`), `GitHub`, `Weekly Status & Risk Report` (`status-report`) |

## 2. Four E-Commerce Official Templates (Live on KIKO Cloud)

Starting `2026-12-06`, the official `kikoteam.com` cloud marketplace added 4 dedicated retail e-commerce roles — each built with explicit human-in-the-loop approval boundaries:

| ID | Role Name | Industry - Focus | Core Responsibilities & Deliverables | Key Human-in-the-Loop (HITL) Boundary |
| :--- | :--- | :--- | :--- | :--- |
| `EC-01` | **E-Commerce Designer** | E-Commerce - Visual Design | Visual production for product hero/lifestyle images, retouching, model outfit swaps, and e-commerce MP4 short videos | Requires confirmation of image count/video duration and estimated credits before batch image runs (≥4 images) or video generation |
| `EC-02` | **E-Commerce Operations Engineer** | E-Commerce - Operations | Builds standardized listing sheets (Excel/CSV) and store-wide catalog audits (broken links, missing images, price anomalies, restricted words, duplicate SKUs); supports connecting storefronts via remote MCP | **Live publishing, price changes, bulk inventory edits, and delisting require human approval; defaults to saving drafts** |
| `EC-03` | **E-Commerce Growth Engineer** | E-Commerce - Growth & Analytics | Competitor comparison matrices, winning-SKU scorecards, GMV/conversion funnel/ROI recomputation workbooks (Excel), and retrospective PPT decks | Pricing adjustments, ad budget shifts, and product launch decisions require ops lead approval |
| `EC-04` | **E-Commerce Support Specialist** | E-Commerce - Customer Support | Pre-sales response drafts, parallel ticket triage sheets, de-escalation replies, complex escalations to humans, and FAQ curation; supports native IM and remote ticketing MCP | **Refunds, reshipments, cash compensation, address/order edits, and out-of-policy promises require human approval** |

> [!TIP]
> `EC-02` (E-Commerce Operations Engineer) and `EC-04` (E-Commerce Support Specialist) work out of the box at L1 using standardized spreadsheets, drafts, and knowledge bases. To connect directly to specific storefronts (such as Shopify, Youzan, or Douyin Shop) or custom OMS/ticketing systems, attach a remote HTTPS MCP server under **Resources → Plugins**.

## 3. Three-Step Wizard & Custom Template Specification

Instantiating an AI employee from any template takes three steps: **Role setup (name, mission, parameters) → Model & integrations → Confirm creation**.

When authoring reusable templates under **Workspace Templates**, a standard template defines **12 structured fields**:

1. Role name
2. Role summary
3. Primary industry
4. Role focus (subcategory)
5. Multi-dimensional tags (2–5 tags across at least 2 dimensions on publish)
6. Target audience
7. Primary deliverables
8. Role instructions (supports `{{parameter}}` template variables)
9. Role parameters
10. Preset capabilities (CapabilityPackages)
11. Model & integration requirements
12. Sample prompts & deliverables (optional)

> [!IMPORTANT]
> **Templates never carry sensitive credentials**: Both Workspace Templates and Official Templates store only CapabilityPackage structures and tool-scope declarations — never the source employee's external account tokens or IM group allowlists. After cloning a template, the target workspace administrator completes credential authorization and group selection.
