<img src="web/public/brand/mark.svg" alt="KIKO" height="40" />

# KIKO（KikoTeam）

企业级自托管 AI 员工协作平台。按岗位配置不同的 AI 员工，绑定大模型、Skill 和 MCP 工具，在 Web 工作台或飞书、钉钉、企业微信群里直接派活。

KIKO 把“聊天”和“干活”拆成了两条线：主对话负责沟通需求、收发文件和同步状态；读表格、跑脚本、调外部接口这类耗时操作会委派到独立的后台任务里执行，不卡住前台继续聊，执行过程中也可以随时补充要求或叫停。遇到需要人拍板的环节，任务可以向指定同事发起人工确认，确认后沿原上下文继续跑；需要接力的事项也能直接转给另一位 AI 员工处理。

## 主要功能

- 渠道接入：支持 Web 私聊和群聊，以及飞书（WebSocket）、钉钉（Stream）、企业微信智能机器人。IM 渠道统一走内网主动长连接，接入时不需要暴露公网入站端口。
- 任务与协同：每个会话带有持久项目目录，支持文件上传、预览与产物发布；后台任务可查看步骤进展、运行中追加输入、随时停止或归档；支持 Web 与 IM 卡片人工确认、跨员工事项交接及三列事项看板。
- 定时与 Webhook：支持对话内定时计划、Cron 周期任务，以及 GitHub、GitLab 和通用签名 Webhook 触发，结果自动发回原群或指定群。
- 能力包与权限：Skill 支持从 ZIP、GitHub、Markdown 版本化导入；远程 HTTP/HTTPS MCP 支持免认证、API Key、Bearer 和 OAuth；通过能力包按私聊、群聊、触发器分别控制授权，按成员或部门限定员工使用范围与跨群历史共享。
- 模型与媒体生成：兼容 OpenAI Chat Completions、OpenAI Responses、Anthropic Messages 三类模型协议，内置官方模型代理与积分体系，支持平台托管的文生图、文生视频和 FFmpeg 视频处理。

目前尚未包含、仍在规划中的能力：容器级强隔离沙箱、本地 stdio MCP 插件托管，以及群聊图片与语音消息理解。

## 快速开始

### 环境要求

在 macOS（13.3+）或 Linux 上运行，宿主机需要：

- Git
- Docker Engine 与 Docker Compose v2（本机未安装时，`./start.sh` 会提供从官方源安装的交互引导）
- 空闲的本机 `18080` 端口

宿主机不需要单独安装 Go、Node.js、Python 或 PostgreSQL。

### 启动服务

```sh
git clone https://github.com/unrealm-ai/kikoteam.git
cd kikoteam
./start.sh
```

首次运行会生成 `.env` 和 `.kiko-local/runtime.env`（自动创建随机数据库密码、认证密钥和内部服务 Token），构建镜像并依次启动 PostgreSQL、Backend（含 Web 前端静态文件）、Event Hub 和 Agent Engine。数据库迁移与内置官方目录会在启动时自动完成；首次拉取依赖和构建通常需要几分钟。

启动完成后，浏览器打开：

```text
http://localhost:18080
```

本地入口仅监听回环地址。同一套 Docker 引擎默认只维护一套本地实例，后续启停请回到原目录执行，不要另克隆一份去覆盖同名数据卷。

### 首次使用

1. 注册账号：本地部署默认关闭邮箱验证，直接用邮箱和密码注册。整个实例中第一个注册并登录的用户自动成为平台管理员。
2. 配置模型：进入「资源库 → 模型」，添加一条模型配置（如 DeepSeek、OpenAI、Claude 等），测试连接后保存。
3. 创建员工并试用：进入「AI 员工市场」，选一个内置模板（例如「经营数据分析师」或「行情简报员」）并绑定刚配好的模型，创建后即可对话、上传项目文件或委派后台任务。

### 常用命令

| 命令 | 说明 |
| --- | --- |
| `./start.sh` 或 `./start.sh up` | 用当前本地代码构建并启动，不拉取 Git 更新 |
| `./start.sh --update` | 快进拉取当前分支上游后再构建并启动 |
| `./start.sh restart` | 有 Git 工作区时先拉取更新再重建启动 |
| `./start.sh init` | 仅初始化本地配置文件 |
| `./start.sh status` | 查看各容器运行状态与健康检查 |
| `./start.sh logs` | 查看服务日志 |
| `./start.sh down` | 停止容器（保留 PostgreSQL 数据卷和 `~/.kiko` 目录） |

完整上手步骤与常见问题见 [5 分钟快速上手](docs/getting-started.md)。如果不想走 Docker，想直接在宿主机编译运行原生进程，参考 [最小会话底座原生运行说明](docs/operations/minimal-agent-runtime.md)。

## 整体架构

![KIKO 平台架构：Backend 负责公网入口、Engine 注册与 Session 分配；event-hub 全局单活主动长连接办公渠道；agent-engine 为每个活跃会话运行独立 Pi 进程；sandbox-runner 管理工作目录与工具进程。](docs/architecture/assets/architecture-sketch-v5.png)

公网流量只进 `backend` 单一域名，`web` 构建为静态资源打包在 `backend` 容器里。`event-hub` 通过 PostgreSQL Advisory Lock 保持全局单活，负责启动时的全库迁移、IM 长连接和业务定时触发，收到事件后交由 `backend` 受理。`backend` 维护业务状态并向 `agent-engine` 分配 Session；`agent-engine` 为每个活跃 Session 托管独立的 `pi --mode rpc` 进程，主对话（`chat`）不申请沙箱，后台任务（`task`）则在 `sandbox-runner` 管理的会话工作目录里调用内置文件/Bash 工具与远程 MCP。

细节设计见 [整体架构速览](docs/architecture/README.md)、[领域模型](docs/architecture/domain-model.md) 与 [会话生命周期](docs/architecture/conversation-lifecycle.md)。

### 组件地图

| 组件 | 实现与部署形态 | 职责 |
| --- | --- | --- |
| [web](web/README.md) | Vue 3.5 + TypeScript + Naive UI，构建为静态资源随 `backend` 同容器发布 | AI 员工工作台、任务与事项协同中心、资源库与工作区管理 |
| [backend](backend/README.md) | Go 1.26+，单公网域名下可多副本 | 前端静态路由、账号与权限、资源与能力包、Engine 注册心跳、Session 分配与内部协作 MCP |
| [event-hub](event-hub/README.md) | Go 1.26+，基于 PostgreSQL Advisory Lock 全局单活（可部署热备） | 启动时自动执行全库 PostgreSQL 迁移；维护飞书/钉钉/企微长连接、业务定时触发与结果投递 |
| [agent-engine](agent-engine/README.md) | Go 1.26+，可多实例 | 为每个活跃 Session 托管专属 `pi --mode rpc` 进程，装配 Skill/MCP 配置，管理沙箱与原生会话历史 |
| [sandbox-runner](sandbox-runner/README.md) | Go 1.26+ 管理进程 + TypeScript [builtin-mcp](sandbox-runner/builtin-mcp/README.md) | 管理会话项目目录与工具子进程，向 Pi 暴露 6 个文件工具与 5 个受管 Bash 工具 |

## 容器镜像

每次推送到 `main`，[GitHub Actions](.github/workflows/images.yml) 会构建三个 `linux/amd64` 镜像，验收通过后以完整 SHA 和 7 位短 SHA 发布到 GHCR；`main` 顶端提交同时更新 `latest` 与托管部署指针 `backend:verified-deploy`。

| GHCR 镜像 | 内容 |
| --- | --- |
| `ghcr.io/unrealm-ai/kikoteam/backend` | Backend 服务与 Web 前端静态资源 |
| `ghcr.io/unrealm-ai/kikoteam/event-hub` | Event Hub 服务与内嵌 PostgreSQL 迁移 SQL |
| `ghcr.io/unrealm-ai/kikoteam/agent-engine` | Agent Engine、Pi 运行时、Sandbox Runner 与 builtin-mcp |

拉取示例（包未公开前需先使用有读取权限的账号登录 GHCR）：

```sh
docker pull ghcr.io/unrealm-ai/kikoteam/backend:latest
```

需要固定版本时，可对已合入 `main` 历史的提交推送 `vX.Y.Z` 标签，走相同验收流程发布不可变版本标签。macOS 上运行 `./start.sh` 会直接从源码构建本机架构镜像。触发规则与手动复验方式见 [镜像发布规范](docs/spec/tagged-multiarch-release.md)。

## 内置目录

系统启动后会自动同步官方内置目录（源码与第三方许可说明见 [backend/internal/platform/service/catalog/](backend/internal/platform/service/catalog/)）：

- AI 员工模板（7 个）：经营数据分析师、会议跟进专员、客户跟进助理、内容运营编辑、用户反馈分析师、研发交付助理、行情简报员
- 官方 Skill（12 个）：项目周报与风险汇总、Excel 合并与公式校验、账表对账、用户反馈归纳、客服 FAQ 整理、竞品与行业简报、多渠道内容初稿、汇报 PPT 制作、GitHub PR 评审、Tavily 资讯检索与核实、A 股收盘简报、视频剪辑与素材合成
- 官方 MCP 插件（13 个）：
  - 平台托管（需在平台管理配置上游服务）：官方文生图、官方文生视频
  - 远程免认证：A 股行情快查、Exa 公开资料检索
  - 远程 API Key / Bearer：GitHub（也支持 OAuth）、Tavily 联网搜索、智谱联网搜索、同花顺 A 股行情、飞书云文档、腾讯会议纪要、钉钉待办、高德地图
  - 远程 OAuth：纷享销客 CRM
- 沙箱内置工具（11 个）：文件工具 `read`、`write`、`edit`、`grep`、`find`、`ls`，受管进程工具 `bash_start`、`bash_poll`、`bash_write`、`bash_terminate`、`bash_list`

## 安全说明

当前版本的沙箱（`sandbox-runner` 与 `builtin-mcp`）是宿主机或容器内的持久目录加同运行账号子进程，**不提供操作系统级或容器级安全隔离**。AI 员工通过 Bash 工具运行的命令和脚本，与 `agent-engine` 进程拥有相同的文件系统与网络访问权限。

面向团队或公网部署前，请先阅读 [SECURITY.md](SECURITY.md) 和 [部署指南](docs/deployment.md)，重点注意：

- 只向受信任的内部成员开放具备代码与脚本执行能力的 AI 员工；
- 公网反向代理必须拦截 `/api/internal/v1/` 及 `/mcp/*` 内部路径；
- 启动后第一时间注册首个管理员账号，开放公网前先在平台管理配置邮件并开启注册邮箱验证。

## 文档与开发

- 使用与部署：[文档中心](docs/README.md) · [5 分钟快速上手](docs/getting-started.md) · [AI 员工与能力包](docs/guides/employees-and-capabilities.md) · [渠道接入与协作](docs/guides/channels-and-collaboration.md) · [部署与环境变量](docs/deployment.md)
- 架构与规范：[设计与开发文档总索引](docs/design-index.md) · [整体架构速览](docs/architecture/README.md) · [编码代理入口（AGENTS.md）](AGENTS.md) · [工程开发规则（AI_RULES.md）](AI_RULES.md)

提交 Issue 或 PR 前请参考 [CONTRIBUTING.md](CONTRIBUTING.md) 并遵守 [行为准则](CODE_OF_CONDUCT.md)。仓库根目录的 `make lint` 和 `make check` 与 GitHub Actions CI 使用同一套静态检查和测试入口。

## 许可证

本项目基于 [KIKO Open Source License](LICENSE)（Apache License 2.0 附加商业限制条款）开放源码：

- 允许个人学习研究、企业或组织内部自托管使用，以及为特定单一客户内部自用提供私有化部署与定制集成；
- 未经许可方书面商业授权，禁止将本项目或其衍生作品作为多租户 SaaS 或托管云服务对外商业化运营或售卖，且禁止移除或篡改前端工作台、管理界面与系统元数据中的 `KIKO`（`KikoTeam`）品牌标识、Logo 和版权归属声明。

第三方依赖与渠道商标归属见 [NOTICE](NOTICE) 及各组件目录下的 `THIRD_PARTY_NOTICES.md`。
