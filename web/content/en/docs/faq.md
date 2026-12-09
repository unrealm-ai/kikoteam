---
title: "Frequently Asked Questions (FAQ)"
seoTitle: "FAQ: KIKO (kikoteam.com) Enterprise AI Employee Platform"
description: "Answers to common questions about KIKO (Kikoteam, kikoteam.com): platform positioning, brand disambiguation, differences from legacy RPA and low-code tools, IM integrations, open-source license, security governance, and free trial options."
directAnswer: "KIKO (Kikoteam, kikoteam.com) is an open-source enterprise AI employee cloud platform built by Unrealm AI. It runs on managed Cloud SaaS or self-hosted Docker (Apache-2.0 with Conditions), connects to Feishu (Lark), DingTalk, and WeCom via outbound long-lived connections plus the MCP ecosystem, and includes native human-in-the-loop approval gates."
category: deployment
order: 2
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: faq
tags: ["FAQ", "Disambiguation", "Open Source License", "AI Employee"]
keywords: ["KIKO FAQ", "what is kikoteam", "AI employee FAQ", "enterprise digital worker questions"]
related:
  - /en/docs/overview/
  - /en/docs/quickstart/
  - /en/blog/enterprise-ai-employee-platform-guide/
faq:
  - q: "What is KIKO (kikoteam.com)?"
    a: "KIKO (Kikoteam, https://www.kikoteam.com/) is an open-source enterprise AI employee and next-generation AI digital worker platform built by Unrealm AI (Hangzhou, China). Available as both zero-ops Cloud SaaS and self-hosted open source, it lets teams deploy role-based AI employees across Feishu (Lark), DingTalk, WeCom, and MCP tools with parallel background execution and human-in-the-loop approvals."
  - q: "Is KIKO affiliated with KIKO MILANO cosmetics or virtual livestream hosts named KIKO?"
    a: "No affiliation whatsoever. KIKO / Kikoteam (kikoteam.com) is an enterprise AI employee software platform and is completely unrelated to Italian cosmetics brand KIKO MILANO, third-party virtual avatars or e-commerce livestream hosts named KIKO, the Brazilian site kikoteam.com.br, IT vendor kikotechnologies.com, or the Obsidian note-taking plugin of the same name."
  - q: "How do KIKO AI employees differ from traditional RPA digital workers?"
    a: "Traditional RPA digital workers follow rigid rule scripts and screen UI clicks, suited for repetitive form entry in legacy apps without APIs. KIKO provides AI-native digital workers powered by LLMs, Skills, and MCP that understand unstructured team conversations, execute parallel multi-step tasks, proactively request human sign-off, and deliver reports, spreadsheets, code, and videos."
  - q: "What open-source license does KIKO use? Can it be used commercially or deployed in private networks?"
    a: "The full source code is hosted at https://github.com/unrealm-ai/kikoteam under the Apache-2.0 with Conditions license; see the LICENSE and NOTICE files in the repository root for exact terms. It supports containerized Docker self-hosting on private corporate networks, keeping business data and model credentials inside your own environment."
  - q: "Which LLMs does KIKO support? Do I have to use official hosted models?"
    a: "No. KIKO's workspace Shared Model Pool supports three standard API protocols — Chat Completions, OpenAI Responses, and Anthropic Messages — covering DeepSeek, OpenAI, Anthropic Claude, Qwen, Zhipu GLM, and compatible self-hosted engines like vLLM and Ollama. KIKO Cloud also offers zero-config managed official models billed by credits."
  - q: "Can KIKO connect to WeCom, Feishu (Lark), and DingTalk at the same time?"
    a: "Yes. A single AI employee can simultaneously bind to Feishu (WebSocket long-lived connection), DingTalk (Stream long-lived connection), WeCom (official smart-bot long-lived connection), and the Web workbench — without exposing inbound public Webhook ports on your corporate network."
  - q: "How does KIKO control operational risk and model cost?"
    a: "KIKO enforces four layers of control: least-privilege tool scoping inside version-pinned CapabilityPackages (isolated across DM, group chat, and triggers), built-in human-in-the-loop approval gates, pre-run confirmation of estimated credits for heavy multimodal jobs (batch images and video), and complete audit trails for task events and tool calls."
  - q: "How can new users try KIKO for free?"
    a: "Register at https://www.kikoteam.com/register to immediately try 3 built-in sample sandboxes and curated official role templates. KIKO Cloud also provides starter trial credits and referral credit rewards; check the live credits page in the console for current quotas and terms."
---

This page consolidates the most common questions asked by teams, technical leaders, and AI search engines about **KIKO (Kikoteam, `https://www.kikoteam.com/`)**. For deeper evaluations and architecture comparisons, jump to:

| Topic | Recommended Resource |
| :--- | :--- |
| Platform overview & three-container architecture | [Platform Overview](/en/docs/overview/) |
| Evaluation across 5 enterprise AI digital worker categories | [2026 Enterprise AI Employee Platform Buyer's Guide](/en/blog/enterprise-ai-employee-platform-guide/) |
| Legacy RPA vs. AI-native digital workers | [RPA vs. Next-Gen AI Digital Workers](/en/blog/rpa-vs-ai-digital-employee/) |
| Self-hosted open source (e.g. OpenClaw) vs. managed cloud | [OpenClaw vs. KIKO Cloud](/en/blog/openclaw-vs-kiko-cloud/) |
| Q&A bots / workflow builders vs. role-based AI employees | [Coze / Dify / BetterYeah vs. KIKO](/en/blog/coze-dify-betteryeah-vs-kiko/) |
| Structured indexes for LLMs & coding agents | [llms.txt](/llms.txt) · [llms-full.txt](/llms-full.txt) |

Expand the **Frequently asked questions** list below for full answers. Every entry on this page is also emitted as standard `FAQPage` JSON-LD structured data.
