---
title: "Self-Hosted & Production Deployment Guide"
seoTitle: "Self-Hosted & Production Deployment Guide (Docker / Nginx / Env Vars)"
description: "Production deployment reference for self-hosting KIKO (Kikoteam, kikoteam.com): three-container topology, mandatory Nginx internal path blocking, core environment variables, rolling upgrades, and backup checklist."
directAnswer: "A production KIKO (Kikoteam, kikoteam.com) deployment runs three container images (backend, event-hub, agent-engine) plus PostgreSQL 16+. Expose only one HTTPS domain pointing to backend:8080, block /api/internal/v1/ and all 6 internal /mcp/* paths with HTTP 403 at the reverse proxy, and disable access logs on /tasks/ to prevent bearer token leaks."
category: deployment
order: 1
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: self-hosted-deployment
tags: ["Self-Hosting", "Deployment", "Docker", "Nginx", "PostgreSQL"]
keywords: ["KIKO deployment", "self-host open source AI employee", "private deployment digital worker", "Kikoteam Docker"]
related:
  - /en/docs/quickstart/
  - /en/docs/security-governance/
  - /en/blog/openclaw-vs-kiko-cloud/
faq:
  - q: "Which of the three services can be horizontally scaled across multiple replicas?"
    a: "Both backend (stateless HTTP/SSE and static Web assets) and agent-engine (session execution; assign each instance a unique, stable KIKO_ENGINE_HOST_ID) scale horizontally across multiple replicas. event-hub uses a global active-standby model — you may run hot-standby instances, and PostgreSQL Advisory Locks elect the active leader automatically."
  - q: "If I enable S3-compatible object storage, do I still need a shared local volume?"
    a: "Yes. S3 (enabled via KIKO_STORAGE_S3_*) stores immutable Skill assets and pinned deliverable file versions. Sandbox working directories and native session histories still require a POSIX filesystem, so multi-replica production deployments must mount the same lock-capable persistent volume at /mnt/kikoteam for backend and agent-engine."
  - q: "What is the recommended order when upgrading to a new version?"
    a: "First back up PostgreSQL, .env, and persistent volumes. Gracefully stop the old event-hub (releasing its Advisory Lock) and start the new version to apply SQL migrations automatically. Next run a one-shot backend sync-catalog job to refresh built-in catalog items. Finally roll backend and agent-engine (using a stop_grace_period of at least 90 seconds)."
---

This guide summarizes the repository deployment reference at [docs/deployment.md](https://github.com/unrealm-ai/kikoteam/blob/main/docs/deployment.md) for engineering and operations teams deploying **KIKO (Kikoteam, `kikoteam.com`)** in production on dedicated servers or private corporate networks.

## 1. Production Container Topology

| Service | Container Image | Default Ports | Scaling Model | Responsibilities |
| :--- | :--- | :--- | :--- | :--- |
| `backend` | `ghcr.io/unrealm-ai/kikoteam/backend` | `8080` | **Horizontally scalable** | Sole public traffic entrypoint (API, SSE, Web static bundle, `/docs`, `/blog`, `/healthz`, `/readyz`) |
| `event-hub` | `ghcr.io/unrealm-ai/kikoteam/event-hub` | `8081` (probes) / `8082` (internal) | **Global active-standby** | Leader election via PostgreSQL Advisory Lock; runs automatic schema migrations, maintains outbound IM connections, and schedules Cron triggers |
| `agent-engine` | `ghcr.io/unrealm-ai/kikoteam/agent-engine` | `8083` (local probe) | **Horizontally scalable** | Requires a unique, stable `KIKO_ENGINE_HOST_ID`; bounds per-host concurrent sessions with `KIKO_ENGINE_CAPACITY` (default `100`) |
| `postgres` | `postgres:16.6` | `5432` | Primary-replica HA / Managed PG | Stores domain facts, config versions, encrypted credential references, and reliable session events |

> [!CAUTION]
> **Never expose `event-hub`, `agent-engine`, or `postgres` ports to the public internet.** Route only a single public HTTPS domain to `backend:8080`.

## 2. Nginx Reverse Proxy & Mandatory Internal Path Blocking

Because `backend:8080` serves both public routes and internal inter-service endpoints, **your public reverse proxy must return HTTP `403` for the following prefixes**:

- `/api/internal/v1/`
- `/mcp/task-delegation`
- `/mcp/platform-plugins/`
- `/mcp/task-space-history`
- `/mcp/task-progress`
- `/mcp/human-confirmations/`
- `/mcp/work-items/`

Reference Nginx server block:

```nginx
server {
    listen 443 ssl http2;
    server_name kiko.example.com;

    # 1. Block public access to internal collaboration APIs and internal MCP endpoints
    location ~ ^/(api/internal/v1|mcp/(task-delegation|task-space-history|task-progress|human-confirmations|work-items|platform-plugins))(/|$) {
        return 403;
    }

    # 2. /tasks/<token> carries a bearer token — never log raw URIs or error details
    location ^~ /tasks/ {
        access_log off;
        error_log /dev/null crit;
        proxy_pass http://kiko_backend;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_cache off;
    }

    # 3. Disable buffering for real-time SSE event streams
    location ~ ^/api/v1/.*/events/stream$ {
        proxy_pass http://kiko_backend;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 3600s;
    }

    # 4. All other public routes (SPA workbench, /docs/, /blog/, /llms.txt, etc.)
    location / {
        proxy_pass http://kiko_backend;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        client_max_body_size 100m;
    }
}
```

## 3. Core Environment Variables Reference

| Variable | Service(s) | Required | Description |
| :--- | :--- | :---: | :--- |
| `DATABASE_URL` | `backend` / `agent-engine` | Yes | PostgreSQL 16+ connection DSN (`event-hub` uses `EVENT_HUB_DATABASE_URL`) |
| `KIKO_AUTH_SECRET` | `backend` | Yes | High-entropy random key (**≥32 bytes**) for session signing and database credential encryption; **never rotate carelessly after initialization** |
| `KIKO_PUBLIC_ORIGIN` | `backend` | Yes | External browser origin (e.g. `https://kiko.example.com`, no trailing `/`) |
| `KIKO_ENGINE_TOKEN` | `backend` / `agent-engine` | Yes | Internal shared auth token (**≥32 bytes**, must match on both services) |
| `KIKO_HUB_TOKEN` | `backend` / `event-hub` | Yes | Internal shared auth token (**≥32 bytes**, must match on both services) |
| `KIKO_STORAGE_LOCAL_ROOT` | `backend` / `agent-engine` | No | Root directory for persistent storage (container default: `/mnt/kikoteam`) |
| `KIKO_STORAGE_S3_*` | `backend` / `agent-engine` | No | Setting any variable enables S3-compatible storage; incomplete config fails fast on startup (no silent fallback to local disk) |
| `KIKO_TRUSTED_PROXY_CIDRS` | `backend` | No | Trusted reverse-proxy subnets (comma-separated CIDRs) |
| `KIKO_MCP_PRIVATE_CIDRS` | `backend` | No | Private-subnet allowlist for remote HTTP MCP servers (loopback and link-local are never permitted) |
| `KIKO_ALLOW_HTTP_IP_ORIGIN` | `backend` | No | Set explicitly to `true` only for plain HTTP + IP access on trusted private networks |

## 4. Three Essential Assets to Back Up (DR & Upgrades)

1. **Full PostgreSQL dump** (`pg_dump` or consistent volume snapshot);
2. **Configuration files & secrets**: `.env` (especially `KIKO_AUTH_SECRET`) and `.kiko-local/`;
3. **Persistent storage & object store**: `KIKO_STORAGE_LOCAL_ROOT` (project files, session histories, upload receipts) plus local or S3 immutable Skill packages and deliverables.
