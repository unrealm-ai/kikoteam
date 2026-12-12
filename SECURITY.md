# 安全模型与安全部署指南（Security Policy）

KIKO 企业级AI员工云平台支持 AI 员工执行代码、读写文件和调用外部业务系统。在自托管或向团队开放使用前，请仔细阅读本安全模型说明。

## 1. 沙箱与代码执行隔离边界（重要）

执行隔离由 Agent Engine 的 `KIKO_SANDBOX_MODE` 决定。普通 Conversation 和派生任务共享一个 Environment，TaskSpace 中的每个独立 Task 拥有自己的 Environment。

| 配置 | 代码执行权限 |
| --- | --- |
| `process`（默认） | Runner、builtin 及其命令使用 Engine 的操作系统账号。独立项目目录用于组织文件，命令继承该账号可用的文件和网络访问权限。应仅向可信成员开放此模式的脚本执行能力。 |
| `podman` | 每个 Environment 在一个 rootless 容器中执行工具。项目和本环境 Runner 账本可写，官方及当前工作区 Skill 目录只读。Pi 历史、Engine 私有配置、平台数据库凭据及容器控制接口留在容器外。 |

在容器模式下，同一 Environment 中运行的任意脚本共享这一边界。宿主、管理 Engine、镜像和挂载的 Skill 由部署者信任。容器保留出站网络，网络访问策略由部署环境控制。两种模式都使用 Session 凭据和执行窗口授权工具，定向停止按 Session 处理。[Environment 详细设计](sandbox-runner/docs/execution-modes.md)

## 2. 凭据保护与密钥管理

- **静态加密存储**：用户在工作台配置的模型 API Key、MCP 插件静态凭据（API Key / Bearer Token）与 OAuth 令牌均使用 `KIKO_AUTH_SECRET`（至少 32 字节）加密后存入 PostgreSQL，前端界面与 API 响应永不回显明文凭据。
- **内部服务鉴权**：
  - `backend` 与 `event-hub` 之间通过 `KIKO_HUB_TOKEN`（32 字节以上）鉴权；
  - `backend` 与 `agent-engine` 之间通过 `KIKO_ENGINE_TOKEN`（32 字节以上）鉴权；
  - 内部 MCP 调用（如任务委派、人工确认、事项交接）使用绑定到具体 `Session` / `Input` / `Assignment` 执行代次的短期专用 Bearer 凭据，且严格拒绝浏览器 Cookie 与 Origin 请求。
- **日志脱敏**：模型提示词正文、工具参数、文件内容以及各类认证材料不会写入普通运行日志。

## 3. 身份、注册与两层权限模型

1. **平台管理员初始化**：实例启动后**第一个成功注册并登录的用户**自动成为平台管理员（`is_platform_admin`）。请在受控网络完成首个管理员登录，再开放公网入口，防止外部用户抢先取得权限。
2. **注册策略加固**：
   - 全新部署默认允许免邮箱验证的密码注册；
   - **面向公网或企业正式部署时**，请先在「设置 → 平台管理 → 邮件与注册」配置并测试邮件，再启用强制邮箱验证和定向邮箱邀请。
3. **两层业务授权**：
   - **员工级使用范围**：通过白名单/黑名单与「群内可用」开关控制哪些人员、飞书/钉钉部门或已核验企微联系人可以与 AI 员工交互；
   - **能力包分场景授权**：每个能力包独立配置私聊、群聊、自动化触发器三个场景的启停与适用范围；运行时在每个轮次（Turn）和每次工具调用前重验当前用户权限与插件账号状态，停用员工或撤销插件授权会立即阻断未开始的调用。

## 4. 网络安全与反向代理边界

1. **必须屏蔽内部 HTTP 路径**：`backend` 的 `/api/internal/v1/` 以及 `/mcp/task-delegation`、`/mcp/task-space-history`、`/mcp/task-progress`、`/mcp/human-confirmations/`、`/mcp/work-items/`、`/mcp/platform-plugins/` 仅供集群内部调用。**公网反向代理必须显式拦截这些路径（返回 403）**，配置示例见 [部署指南](docs/deployment.md#2-反向代理与必须屏蔽的内部路径)。
2. **远程 MCP SSRF 防护**：当用户在资源库配置远程 HTTP/HTTPS MCP 地址时，Backend 默认拦截所有指向环回地址（`127.0.0.0/8`、`::1`）、链路本地地址（`169.254.0.0/16` 等云厂商元数据地址）以及私有内网网段的请求。仅当管理员在环境变量 `KIKO_MCP_PRIVATE_CIDRS` 中显式列入允许的内网 CIDR 时，才允许连接对应私网网段内的自建 MCP 服务（环回与链路本地地址始终禁止）。
3. **HTTPS 与 Origin 校验**：生产环境必须通过 HTTPS 暴露 `KIKO_PUBLIC_ORIGIN`。非 localhost 的纯 HTTP IP 访问默认被拒绝（除非内网测试显式开启 `KIKO_ALLOW_HTTP_IP_ORIGIN=true`）。

## 5. 生产环境安全检查清单

- [ ] 启动后已第一时间注册首个账号，确认取得平台管理员权限
- [ ] 已在平台管理开启邮件和强制邮箱验证（或限制网络仅内网可达）
- [ ] `KIKO_AUTH_SECRET`、`KIKO_HUB_TOKEN`、`KIKO_ENGINE_TOKEN` 均为独立生成的 32 字节以上高熵随机值
- [ ] 公网反向代理已配置 TLS，并已屏蔽 `/api/internal/v1/` 与 `/mcp/*` 内部路径
- [ ] PostgreSQL、`event-hub`（8081/8082）、`agent-engine`（8083）端口均未暴露到公网
- [ ] 已定期备份 PostgreSQL 数据库、`.env`、`.kiko-local/` 与持久存储目录

## 6. 报告安全漏洞

如果你在 KIKO 中发现了潜在的安全漏洞，**请勿在公开的 GitHub Issue 中直接披露利用细节**。请通过 GitHub 仓库的 **Security Advisories（Report a vulnerability）** 私密提交漏洞报告，附上复现步骤、影响范围与相关配置说明，我们会尽快确认并处理。
