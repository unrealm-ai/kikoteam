---
title: "开源自托管与生产部署指南"
seoTitle: "开源自托管与生产多实例部署指南（Docker / Nginx / 环境变量）"
description: "面向运维与自托管团队的 KIKO（Kikoteam，kikoteam.com）生产部署参考：三镜像拓扑、Nginx 必须拦截的内部路径、核心环境变量、平滑升级与备份清单。"
directAnswer: "KIKO（Kikoteam，kikoteam.com）生产环境由 backend、event-hub、agent-engine 三个容器镜像加 PostgreSQL 16+ 组成。公网仅需暴露一个 HTTPS 域名指向 backend:8080，并在反向代理层拦截 /api/internal/v1/ 与 6 个内部 /mcp/* 路径，同时关闭 /tasks/ 访问日志以防 bearer 泄露。"
category: deployment
order: 1
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: self-hosted-deployment
tags: ["开源部署", "自托管", "Docker", "Nginx", "PostgreSQL"]
keywords: ["KIKO部署", "开源AI员工自托管", "企业私有化部署数字员工", "Kikoteam Docker"]
related:
  - /docs/quickstart/
  - /docs/security-governance/
  - /blog/openclaw-vs-kiko-cloud/
faq:
  - q: "三个服务中哪些支持水平扩展多副本？"
    a: "backend（无状态 HTTP/SSE 与 Web 静态资源）和 agent-engine（会话执行，需为每个实例配置唯一稳定的 KIKO_ENGINE_HOST_ID）均支持多实例水平扩展；event-hub 为全局单活架构（可部署热备实例，通过 PostgreSQL Advisory Lock 自动选主）。"
  - q: "启用 S3 对象存储后，还需要挂载共享本地目录吗？"
    a: "需要。S3（通过 KIKO_STORAGE_S3_* 启用）用于存放不可变 Skill 资产与固定交付文件版本；沙箱工作目录与原生会话历史仍依赖 POSIX 文件系统，因此多副本生产部署中 backend 与 agent-engine 需挂载同一份支持文件锁的持久卷到 /mnt/kikoteam。"
  - q: "升级新版本时需要注意什么顺序？"
    a: "先完整备份 PostgreSQL、.env 与持久卷；再优雅停止旧版 event-hub（释放 Advisory Lock）并启动新版自动执行 SQL 迁移；随后运行一次性 backend sync-catalog 同步内置目录；最后滚动更新 backend 与 agent-engine（建议设置 90 秒以上 stop_grace_period）。"
---

本指南提炼自开源仓库 [docs/deployment.md](https://github.com/unrealm-ai/kikoteam/blob/main/docs/deployment.md)，面向希望在自有服务器或企业内网生产部署 **KIKO（Kikoteam，`kikoteam.com`）** 的研发与运维团队。

## 一、生产容器拓扑

| 服务 | 镜像 | 默认端口 | 副本策略 | 职责说明 |
| :--- | :--- | :--- | :--- | :--- |
| `backend` | `ghcr.io/unrealm-ai/kikoteam/backend` | `8080` | **可多副本扩展** | 唯一对外接收公网流量的服务（API、SSE、Web 静态资源、`/docs`、`/blog`、`/healthz`、`/readyz`） |
| `event-hub` | `ghcr.io/unrealm-ai/kikoteam/event-hub` | `8081`（探针）<br>`8082`（内部） | **全局单活（可热备）** | PostgreSQL Advisory Lock 自动选主；自动执行数据库迁移、维护 IM 长连接与定时触发 |
| `agent-engine` | `ghcr.io/unrealm-ai/kikoteam/agent-engine` | `8083`（本机探针） | **可多实例扩展** | 需设置唯一稳定 `KIKO_ENGINE_HOST_ID`，通过 `KIKO_ENGINE_CAPACITY`（默认 `100`）控制单机并发会话上限 |
| `postgres` | `postgres:16.6` | `5432` | 主从 HA / 托管 PG | 存储业务事实、配置版本、加密凭据引用与可靠会话事件 |

> [!CAUTION]
> **切勿将 `event-hub`、`agent-engine` 或 `postgres` 的端口暴露到公网。** 公网只需将单一 HTTPS 域名转发到 `backend:8080`。

## 二、Nginx 反向代理与必须拦截的内部路径

`backend:8080` 同时承载公网路由与内部组件协作端点，**公网入口必须返回 `403` 拒绝外部访问以下前缀**：

- `/api/internal/v1/`
- `/mcp/task-delegation`
- `/mcp/platform-plugins/`
- `/mcp/task-space-history`
- `/mcp/task-progress`
- `/mcp/human-confirmations/`
- `/mcp/work-items/`

核心 Nginx 配置片段示例：

```nginx
server {
    listen 443 ssl http2;
    server_name kiko.example.com;

    # 1. 严禁公网访问内部协作 API 与内部 MCP 端点
    location ~ ^/(api/internal/v1|mcp/(task-delegation|task-space-history|task-progress|human-confirmations|work-items|platform-plugins))(/|$) {
        return 403;
    }

    # 2. /tasks/<token> 包含 bearer，严禁记录原始 URI 与错误详情
    location ^~ /tasks/ {
        access_log off;
        error_log /dev/null crit;
        proxy_pass http://kiko_backend;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_cache off;
    }

    # 3. 实时 SSE 事件流关闭缓冲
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

    # 4. 其余公开路由（含 SPA 工作台、/docs/、/blog/、/llms.txt 等）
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

## 三、关键环境变量速查

| 变量名 | 所属服务 | 必填 | 说明 |
| :--- | :--- | :---: | :--- |
| `DATABASE_URL` | `backend` / `agent-engine` | 是 | PostgreSQL 16+ 连接 DSN（`event-hub` 使用 `EVENT_HUB_DATABASE_URL`） |
| `KIKO_AUTH_SECRET` | `backend` | 是 | **≥32 字节**高熵随机密钥，用于会话签名与数据库凭据加密；**初始化后严禁随意更换** |
| `KIKO_PUBLIC_ORIGIN` | `backend` | 是 | 外部访问 Origin（如 `https://kiko.example.com`，末尾不带 `/`） |
| `KIKO_ENGINE_TOKEN` | `backend` / `agent-engine` | 是 | **≥32 字节**内部认证密钥（两端一致） |
| `KIKO_HUB_TOKEN` | `backend` / `event-hub` | 是 | **≥32 字节**内部认证密钥（两端一致） |
| `KIKO_STORAGE_LOCAL_ROOT` | `backend` / `agent-engine` | 否 | 持久存储根目录，容器默认 `/mnt/kikoteam` |
| `KIKO_STORAGE_S3_*` | `backend` / `agent-engine` | 否 | 任一非空即启用 S3 兼容存储；配置不完整会直接拒绝启动（不静默回退本地） |
| `KIKO_TRUSTED_PROXY_CIDRS` | `backend` | 否 | 可信反向代理网段（逗号分隔 CIDR） |
| `KIKO_MCP_PRIVATE_CIDRS` | `backend` | 否 | 允许远程 HTTP MCP 访问的私网网段白名单（永不允许 loopback/link-local） |
| `KIKO_ALLOW_HTTP_IP_ORIGIN` | `backend` | 否 | 仅可信内网纯 HTTP + IP 访问时显式设为 `true` |

## 四、灾备与升级必须备份的三项资产

1. **PostgreSQL 完整转储**（`pg_dump` 或一致性卷快照）；
2. **配置文件与密钥**：`.env`（尤其 `KIKO_AUTH_SECRET`）与 `.kiko-local/`；
3. **持久化目录与对象存储**：`KIKO_STORAGE_LOCAL_ROOT`（项目文件、会话历史、上传回执）以及本地/S3 不可变 Skill 与交付文件。
