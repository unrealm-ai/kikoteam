---
title: "5-Minute Quickstart (Cloud & Docker Self-Hosting)"
seoTitle: "Quickstart: Launch KIKO Enterprise AI Employee Platform in 5 Minutes"
description: "Get started with KIKO (Kikoteam, kikoteam.com) on KIKO Cloud or spin up a complete self-hosted stack locally with Docker Compose and ./start.sh."
directAnswer: "Start on KIKO Cloud at kikoteam.com/register to try 3 interactive sandboxes immediately, or clone github.com/unrealm-ai/kikoteam and run ./start.sh with Docker Compose v2 to launch a full local instance at http://localhost:18080 in minutes."
category: getting-started
order: 2
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: quickstart
tags: ["Quickstart", "Docker", "Self-Hosting", "MCP"]
keywords: ["KIKO quickstart", "install Kikoteam", "self-host AI employee", "open source AI coworker Docker"]
related:
  - /en/docs/overview/
  - /en/blog/enterprise-ai-employee-platform-guide/
steps:
  - name: "Choose Cloud or clone the open-source repository"
    text: "Sign up at https://www.kikoteam.com/register for zero-ops cloud usage, or run git clone https://github.com/unrealm-ai/kikoteam.git and execute ./start.sh."
  - name: "Create the initial admin account"
    text: "Register with email and password at http://localhost:18080. The first successfully signed-in account automatically becomes the platform administrator."
  - name: "Configure and probe an LLM endpoint"
    text: "In Resources -> Models, add a model using Chat Completions, OpenAI Responses, or Anthropic Messages protocol, run Test Connection, and save."
  - name: "Instantiate an AI employee from a template"
    text: "Open the AI Employee Marketplace, choose a curated template, and complete the 3-step wizard (role setup, model & integrations, confirm)."
  - name: "Delegate a parallel background task"
    text: "Send a multi-step assignment in the conversation workbench; keep chatting in the foreground while the task produces downloadable artifacts."
faq:
  - q: "What are the prerequisites for local Docker self-hosting?"
    a: "macOS 13.3+ or Linux (Ubuntu 22.04+ / Debian 11+), Git, Docker Engine, and Docker Compose v2 with at least 2 CPU cores, 4 GB RAM, and 10 GB free disk space."
  - q: "Do I need an SMTP mail server to test locally?"
    a: "No. Fresh self-hosted deployments allow direct email + password registration (10–72 UTF-8 bytes) without SMTP. You can optionally configure and test SMTP later in Platform Admin."
  - q: "Which LLM API protocols does KIKO support?"
    a: "KIKO supports Chat Completions (OpenAI, DeepSeek, Qwen, vLLM, Ollama-compatible), OpenAI Responses API, and Anthropic Messages API."
---

Choose either **managed KIKO Cloud** (zero setup) or **open-source local Docker** to run your first **KIKO (Kikoteam, `kikoteam.com`)** background task in about 5 minutes.

## Option 1: KIKO Cloud (Zero Ops)

1. Register at [https://www.kikoteam.com/register](/register).
2. Open the **AI Employee Marketplace** and try the **3 built-in sample sandboxes**:
   - Parallel customer-complaint triage
   - Post-meeting action-item follow-up
   - Autonomous payment-alert troubleshooting
3. Or select any curated official template and click **Create from template** to launch a live teammate.

## Option 2: Local Self-Hosting with Docker Compose

### 1. Prerequisites

- macOS 13.3+ or Linux (Ubuntu 22.04+ / Debian 11+ recommended)
- Git, **Docker Engine**, and **Docker Compose v2**
- Minimum **2 vCPU, 4 GB RAM, 10 GB disk**

### 2. Clone and Start

```sh
git clone https://github.com/unrealm-ai/kikoteam.git
cd kikoteam
./start.sh
```

On first run, `./start.sh` generates `0600`-permissioned `.env` secrets (`KIKO_AUTH_SECRET`, DB credentials), builds the containers, starts PostgreSQL 16.6, applies migrations via `event-hub`, runs `template-catalog` to seed the **7 built-in role templates, 12 official Skills, and official MCP plugins**, and launches `agent-engine`.

Once ready, open:

```text
http://localhost:18080
```

> [!IMPORTANT]
> The **first account to register and sign in** is initialized as the instance platform administrator (`is_platform_admin`). Never rotate `KIKO_AUTH_SECRET` carelessly after initialization because stored model and plugin credentials are encrypted with it.

### 3. Add a Model Profile

1. Navigate to **Resources → Models** and click **Add Model**.
2. Pick a protocol (`Chat Completions`, `Responses`, or `Anthropic Messages`), supply your Base URL, Model ID, and API Key.
3. Click **Test Connection**. KIKO probes the endpoint from the backend and requires a passing text-probe receipt before saving.

### 4. Production Deployment Notes

When moving to production behind Nginx, Caddy, or Kubernetes Ingress, expose only `backend:8080` over HTTPS and **block internal paths** (`/api/internal/v1/` and internal `/mcp/*` endpoints) at the proxy layer. See the full repository guide at [docs/deployment.md](https://github.com/unrealm-ai/kikoteam/blob/main/docs/deployment.md) or our [Chinese production deployment guide](/docs/self-hosted-deployment/).
