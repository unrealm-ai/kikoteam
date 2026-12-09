---
title: "安全、权限与企业级治理"
seoTitle: "安全与权限治理：RBAC、能力包隔离、凭据加密与私网防护"
description: "全面了解 KIKO（Kikoteam，kikoteam.com）的安全架构：工作区 RBAC、分场景授权、密钥加密存储、渠道身份核验、任务链接防泄漏与 SSRF/私网白名单。"
directAnswer: "KIKO（Kikoteam，kikoteam.com）将所有权限裁决收敛在 Backend 服务端：提供工作区 owner/admin/member 三级角色、能力包版本锁定与三场景授权（私聊/群聊/触发器）、凭据加密不回显、Cookie+CSRF 防护、邀请/任务链接 no-referrer 防泄漏及 MCP 私网白名单。"
category: governance
order: 2
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: security-governance
tags: ["安全", "权限", "RBAC", "治理", "隐私"]
keywords: ["AI员工安全", "企业AI权限治理", "数字员工合规", "KIKO安全架构", "MCP安全"]
related:
  - /docs/human-in-the-loop/
  - /docs/im-channels/
  - /docs/self-hosted-deployment/
faq:
  - q: "普通成员（member）可以查看或导出工作区的模型 API Key 和插件密钥吗？"
    a: "不能。不仅 member 为只读角色，连 owner/admin 在保存模型、SMTP、OAuth 或 MCP 密钥后，接口与前端界面也都绝不回显明文凭据；所有密钥均使用 KIKO_AUTH_SECRET 加密存于数据库。"
  - q: "为什么 KIKO 默认全局保留 Referrer-Policy: no-referrer？"
    a: "KIKO 的匿名任务详情链接（/tasks/<token>）和邀请链接（/invite/<token>）可能携带敏感 bearer 凭证。保持 no-referrer、no-store 与 X-Robots-Tag: noindex, nofollow, noarchive 可防止凭证通过外链跳转头或搜索引擎索引泄露。"
  - q: "企业如何防止内部 MCP 配置被滥用于 SSRF 探测本机端口？"
    a: "自托管默认拒绝访问私网地址；仅当运维人员通过 KIKO_MCP_PRIVATE_CIDRS 显式加入可信私网网段白名单时才放行，且环回地址（loopback）与链路本地地址（link-local）永不允许访问。"
---

面向真实企业组织，KIKO（Kikoteam，`kikoteam.com`）遵循 **“默认拒绝、最小权限、服务端裁决、状态诚实”** 四项安全工程原则。前端仅根据服务端返回的可执行操作渲染界面，所有鉴权与边界校验均由 `backend` 在执行前强制实施。

## 一、身份认证与角色权限（RBAC）

| 层级 | 角色 | 核心权限范围 |
| :--- | :--- | :--- |
| **实例级** | `is_platform_admin`（平台管理员） | 管理平台官方模板、官方模型与积分、SMTP 邮件与注册策略、GitHub 插件 OAuth、公开落地页及用户平台角色 |
| **工作区级** | `owner` / `admin` | 管理工作区设置、成员邀请与启停、共享模型池、Skill/MCP 资源库、AI 员工配置、能力包授权、IM 渠道绑定与触发器 |
| **工作区级** | `member` | 在获授权范围内与 AI 员工对话、委派任务、查看本人或获授权任务记录与产物、答复指派给本人的人工确认；配置页面只读 |

- **会话机制**：真实模式严格使用 **HttpOnly Cookie**（HTTPS 下自动启用 `Secure`），不使用 `localStorage` 存储会话 Bearer；所有写操作均校验 **CSRF 防护头**。
- **乐观并发控制（CAS）**：工作区设置、成员角色、模型、员工配置、使用范围与落地页均携带资源 `version`，避免多人同时修改静默覆盖。

## 二、四层独立授权矩阵

在 KIKO 中，一次跨渠道工具调用必须同时通过 **4 道独立防线**：

1. **员工使用范围**：该成员 / 部门 / 群是否在员工的「统一使用配置」白名单内，且未被黑名单命中（**拒绝优先**）；
2. **能力包场景范围**：该能力包是否对当前来源场景（`私聊` / `群聊` / `触发器`）放行；
3. **工具操作子集**：当前要执行的 MCP Tool 是否属于该能力包显式勾选的操作清单；
4. **群历史共享策略**：如需读取其他群上下文，是否命中显式配置的互通组或单向同步规则。

> [!NOTE]
> **外部身份代次绑定**：每个 IM 外部主体均记录 `binding_id` 与 `identity_epoch`。更换机器人凭据后，旧代次身份引用自动失效；未解析的旧 ID 会保留在界面供管理员显式清理，绝不按同名静默替换成新账号。

## 三、凭据与密钥保护

- **落盘加密、永不回显**：大模型 API Key、MCP 插件密钥、IM 机器人 Secret、SMTP 密码与 OAuth Client Secret 均基于 32 字节以上高熵 `KIKO_AUTH_SECRET` 加密存储，编辑界面留空即沿用原密文，更换目标地址/协议时强制重新测试并替换，防止旧密钥被误发给新主机。
- **一次性 Webhook 密钥**：新建外部事件触发器时，密钥仅在浏览器内存展示一次，关闭面板立即清除。
- **模型连通回执防篡改**：配置模型时必须先由 Backend 完成真实连通测试并签发短期回执；修改任意地址或凭据即作废回执，保存时服务端二次核验。

## 四、链接与网络边界防护

| 防护对象 | 平台内建措施 | 部署侧配合建议 |
| :--- | :--- | :--- |
| `/tasks/<token>` 任务分享链接 | `Cache-Control: no-store`、`Referrer-Policy: no-referrer`、`X-Robots-Tag: noindex, nofollow, noarchive` | Nginx/CDN/WAF 必须关闭该路径原始 URI 日志（见 [开源部署指南](/docs/self-hosted-deployment/)） |
| `/invite/<token>` 工作区邀请 | 读取后立即从地址栏移除、仅存页面内存、不写 Storage/日志、上述同级安全响应头 | 避免在反向代理访问日志记录完整邀请 URL |
| 内部协作与内部 MCP 路径 | 仅限内部 `KIKO_ENGINE_TOKEN` / `KIKO_HUB_TOKEN` 调用 | 必须在公网反向代理层返回 `403` 拦截 `/api/internal/v1/` 及 6 个内部 `/mcp/*` 前缀 |
| 远程 MCP 出站请求 | 默认阻断私网、永久禁止 loopback 与 link-local | 如需访问企业内网 MCP，仅在 `KIKO_MCP_PRIVATE_CIDRS` 配置精确 CIDR |
| Markdown 渲染 | 会话与静态文档均禁用原始 HTML，拦截 `javascript:`/`data:` 协议，外链隔离新窗口 | — |
