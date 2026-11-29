<div align="center">
  <img src="web/public/brand/mark.svg" alt="KIKO" height="52" />
  <h1>KIKO (KikoTeam)</h1>
  <p>开源企业级 AI 员工云平台，按岗位配置大模型、Skill 与 MCP 工具，在 Web 工作台和飞书、钉钉、企业微信群里协作派活。</p>
  <p>
    <a href="https://kiko.weizhilingyu.com">在线体验</a> · <a href="docs/getting-started.md">快速上手</a> · <a href="docs/deployment.md">部署文档</a> · <a href="docs/README.md">文档中心</a> · <a href="https://github.com/unrealm-ai/kikoteam/issues">反馈讨论</a>
  </p>
  <a href="https://kiko.weizhilingyu.com"><img alt="Online" src="https://img.shields.io/badge/online-kiko.weizhilingyu.com-25C795?labelColor=black&style=flat-square" /></a>
  <img alt="Images Workflow" src="https://img.shields.io/github/actions/workflow/status/unrealm-ai/kikoteam/images.yml?label=images&labelColor=black&logo=githubactions&logoColor=white&style=flat-square" />
  <img alt="Lint Workflow" src="https://img.shields.io/github/actions/workflow/status/unrealm-ai/kikoteam/lint.yml?label=lint&labelColor=black&logo=githubactions&logoColor=white&style=flat-square" />
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/License-Apache_2.0_with_Conditions-blue?labelColor=black&style=flat-square" /></a><br>
  <img alt="Contributors" src="https://img.shields.io/github/contributors/unrealm-ai/kikoteam?color=25C795&labelColor=black&style=flat-square" />
  <img alt="Stars" src="https://img.shields.io/github/stars/unrealm-ai/kikoteam.svg?logo=github&style=flat-square" />
  <img alt="Forks" src="https://img.shields.io/github/forks/unrealm-ai/kikoteam?style=flat-square" />
  <img alt="Issues" src="https://img.shields.io/github/issues/unrealm-ai/kikoteam?style=flat-square" />
</div>

## 版本说明

- 线上产品站：[kiko.weizhilingyu.com](https://kiko.weizhilingyu.com) — 官方托管版，注册登录即可体验 KIKO 助手、官方员工模板、内置技能与插件。
- 开源自托管版：本仓库完整源码，支持通过 `./start.sh` 在 macOS / Linux 本机或企业内网部署，数据与模型凭据留在自有环境。

## 截图预览

<table>
  <tr>
    <td><img src="docs/assets/preview-home.png" alt="首页与 AI 员工体验场景" /></td>
    <td><img src="docs/assets/preview-market.png" alt="AI 员工市场" /></td>
  </tr>
  <tr>
    <td><img src="docs/assets/preview-chat.png" alt="协作对话与项目文件" /></td>
    <td><img src="docs/assets/preview-tasks.png" alt="后台任务记录" /></td>
  </tr>
  <tr>
    <td><img src="docs/assets/preview-skills.png" alt="官方技能库" /></td>
    <td><img src="docs/assets/preview-plugins.png" alt="官方插件库" /></td>
  </tr>
</table>

## 功能列表

<details>
<summary><strong>🤖 AI 员工与模板市场</strong></summary>
<ul>
<li>内置 7 个官方岗位模板：经营数据分析师、行情简报员、会议跟进专员、内容运营编辑、客户跟进助理、用户反馈分析师、研发交付助理</li>
<li>支持工作区自定义模板发布与复用，从模板创建时自动复制配置、互不影响</li>
<li>内置 KIKO 助手与 3 组交互体验场景（并行推进任务、主动找人确认、自主排障恢复），开箱即可试跑</li>
<li>支持按岗位绑定大模型、角色说明、能力包、渠道连接与自动触发规则</li>
</ul>
</details>

<details>
<summary><strong>💬 协作对话与办公群聊</strong></summary>
<ul>
<li>支持 Web 私聊/群聊，以及飞书（WebSocket）、钉钉（Stream）、企业微信智能机器人</li>
<li>IM 渠道统一由内网主动建连，接入时不需要开放公网入站端口</li>
<li>前台对话与后台执行分离：耗时任务转入后台运行，期间可继续聊天、追加要求或叫停</li>
<li>每个会话自带持久项目目录，支持文件拖拽上传、在线预览、产物发布与下载</li>
</ul>
</details>

<details>
<summary><strong>🤝 后台任务与人机协同</strong></summary>
<ul>
<li>对话内展示触发任务卡片、执行步骤进展与已发布的图片/视频/文件产物</li>
<li>任务中心提供任务记录、日志与产物查看、运行中补充输入（Steer / Queue）、停止与归档</li>
<li>后台任务遇到关键决策可向指定成员发起人工确认，支持 Web 工作台与 IM 卡片答复后沿原上下文继续执行</li>
<li>支持跨 AI 员工转派事项，在三列协作事项看板与任务空间（TaskSpace）中跟进验收</li>
</ul>
</details>

<details>
<summary><strong>⏰ 定时计划与外部事件触发</strong></summary>
<ul>
<li>支持对话内定时计划与 Cron 周期任务</li>
<li>支持 GitHub、GitLab 及通用签名 Webhook 触发后台任务</li>
<li>同一事件或同一期计划严格幂等去重，执行结果可直接投递回原群或指定工作群</li>
</ul>
</details>

<details>
<summary><strong>🧩 Skill、MCP 插件与权限边界</strong></summary>
<ul>
<li>内置 12 个官方 Skill（周报、Excel 校验、对账、反馈归纳、FAQ、竞品简报、内容初稿、PPT、PR 评审、Tavily 检索、收盘简报、视频剪辑），支持 ZIP / GitHub / Markdown 版本化导入</li>
<li>内置 13 个官方 MCP 插件：2 个平台托管（官方文生图、官方文生视频）+ 11 个远程 HTTP/HTTPS MCP（免认证、API Key、Bearer、OAuth，覆盖 GitHub、飞书云文档、钉钉待办、腾讯会议纪要、高德地图、纷享销客 CRM、Tavily、Exa、智谱搜索、A 股行情等）</li>
<li>通过能力包按私聊、群聊、触发器分别配置工具授权范围，运行时逐轮重验权限</li>
<li>支持按工作区成员、飞书/钉钉部门或企微联系人控制员工可用范围与跨群历史共享</li>
</ul>
</details>

<details>
<summary><strong>🎛️ 模型接入、媒体生成与沙箱工具</strong></summary>
<ul>
<li>兼容 OpenAI Chat Completions、OpenAI Responses、Anthropic Messages 三类模型协议</li>
<li>内置官方模型代理与积分管理，支持平台级文生图、文生视频与 FFmpeg 视频处理</li>
<li>沙箱内置 11 个工具：文件操作 <code>read</code> / <code>write</code> / <code>edit</code> / <code>grep</code> / <code>find</code> / <code>ls</code>，受管进程工具 <code>bash_start</code> / <code>bash_poll</code> / <code>bash_write</code> / <code>bash_terminate</code> / <code>bash_list</code></li>
</ul>
</details>

> 规划中：容器级强隔离沙箱、本地 stdio MCP 插件托管、群聊图片与语音消息理解。内置目录源码与许可清单见 [backend/internal/platform/service/catalog/](backend/internal/platform/service/catalog/)。

## 技术栈

- **前端**：Vue 3.5 + TypeScript + Vite + Naive UI
- **后端服务**：Go 1.26+（`backend`、`event-hub`、`agent-engine`、`sandbox-runner`）
- **Agent 运行时**：Pi（`@earendil-works/pi-coding-agent`，`--mode rpc`）+ TypeScript `builtin-mcp`（Node.js 24+）
- **数据库与存储**：PostgreSQL 16（Goose 自动迁移 + Advisory Lock 全局选主）+ 本地目录 / S3 兼容对象存储
- **部署**：Docker Compose v2 / GHCR 预构建镜像

## 架构与组件

![KIKO 平台架构](docs/architecture/assets/architecture-sketch-v5.png)

公网流量统一进 `backend` 单一域名（`web` 静态文件随 `backend` 同容器打包）。`event-hub` 通过 PostgreSQL Advisory Lock 保持全局单活，负责启动迁移、IM 长连接和定时触发；`agent-engine` 按 `backend` 分配为每个活跃 Session 运行独立 `pi --mode rpc` 进程，`chat` 不申请沙箱，`task` 则通过 `sandbox-runner` 在会话项目目录内调用内置工具和远程 MCP。详见 [整体架构速览](docs/architecture/README.md)、[领域模型](docs/architecture/domain-model.md) 与 [会话生命周期](docs/architecture/conversation-lifecycle.md)。

### 组件地图

| 组件 | 技术与部署形态 | 职责 |
| --- | --- | --- |
| [web](web/README.md) | Vue 3.5 + TypeScript，构建为静态文件随 `backend` 同容器发布 | AI 员工工作台、任务与事项协同中心、资源库与工作区管理 |
| [backend](backend/README.md) | Go 1.26+，单公网域名下可多副本 | 静态路由、账号权限、资源与能力包、Engine 注册心跳、Session 分配与内部协作 MCP |
| [event-hub](event-hub/README.md) | Go 1.26+，基于 PostgreSQL Advisory Lock 全局单活（可部署热备） | 启动时自动执行 PostgreSQL 迁移；维护飞书/钉钉/企微长连接、业务定时触发与结果投递 |
| [agent-engine](agent-engine/README.md) | Go 1.26+，可多实例 | 为每个活跃 Session 托管专属 `pi --mode rpc` 进程，装配 Skill/MCP 配置，管理沙箱与原生历史 |
| [sandbox-runner](sandbox-runner/README.md) | Go 1.26+ 管理进程 + TypeScript [builtin-mcp](sandbox-runner/builtin-mcp/README.md) | 管理会话工作目录与工具进程，向 Pi 暴露 6 个文件工具与 5 个受管 Bash 工具 |

## 快速开始

完整上手流程见 [5 分钟快速上手](docs/getting-started.md)，生产拓扑与环境变量参考见 [部署与配置指南](docs/deployment.md)。

### 使用 Docker Compose 一键启动

宿主机需要 macOS（13.3+）或 Linux，提前准备好 Git、Docker Engine + Docker Compose v2（未安装时 `./start.sh` 会引导安装）以及空闲的 `18080` 端口。无需在宿主机安装 Go、Node.js、Python 或 PostgreSQL。

```bash
git clone https://github.com/unrealm-ai/kikoteam.git
cd kikoteam
./start.sh
```

首次启动会自动生成 `.env` 与 `.kiko-local/runtime.env`（随机数据库密码、认证密钥和内部 Token），构建镜像并依次拉起 PostgreSQL、Backend、Event Hub 与 Agent Engine，同时自动完成数据库迁移和内置官方目录同步。启动完成后访问：

```text
http://localhost:18080
```

> 本地入口默认只监听回环地址。同一个 Docker 引擎默认只维护一套本地实例，后续启停请回到原目录操作，不要另克隆一份覆盖同名数据卷。

首次打开页面后：
1. 注册账号：本地部署默认关闭邮箱验证，**第一个注册并登录的用户自动成为平台管理员**。
2. 添加模型：进入「资源库 → 共享模型池」，填写模型协议（OpenAI / Anthropic）、Base URL、Model ID 和 API Key，测试连接后保存。
3. 创建员工：在「AI 员工市场」任选一个官方模板绑定模型，或直接使用内置 KIKO 助手体验对话与后台任务。

常用管理命令：

| 命令 | 说明 |
| --- | --- |
| `./start.sh` / `./start.sh up` | 基于当前本地源码构建并启动，不拉取 Git 更新 |
| `./start.sh --update` | 快进拉取当前分支上游后再构建启动 |
| `./start.sh restart` | 有 Git 工作区时先拉取更新再重启 |
| `./start.sh init` | 仅初始化本地配置文件 |
| `./start.sh status` | 查看各容器运行与健康检查状态 |
| `./start.sh logs` | 查看服务日志 |
| `./start.sh down` | 停止容器（保留 PostgreSQL 数据卷与 `~/.kiko` 目录） |

### 容器镜像

每次推送到 `main`，[GitHub Actions](.github/workflows/images.yml) 会构建以下三个 `linux/amd64` 镜像，验收通过后按完整 SHA 和 7 位短 SHA 发布到 GHCR；`main` 顶端提交同时更新 `latest` 与托管部署指针 `backend:verified-deploy`。

| GHCR 镜像 | 内容 |
| --- | --- |
| `ghcr.io/unrealm-ai/kikoteam/backend` | Backend 服务与 Web 前端静态资源 |
| `ghcr.io/unrealm-ai/kikoteam/event-hub` | Event Hub 服务与内嵌 PostgreSQL 迁移文件 |
| `ghcr.io/unrealm-ai/kikoteam/agent-engine` | Agent Engine、Pi 运行时、Sandbox Runner 与 builtin-mcp |

```bash
docker pull ghcr.io/unrealm-ai/kikoteam/backend:latest
```

需要固定版本时，可对已合入 `main` 历史的提交推送 `vX.Y.Z` 标签发布不可变版本镜像。macOS 上运行 `./start.sh` 会从源码构建本机镜像。详细触发与复验规则见 [镜像发布规范](docs/spec/tagged-multiarch-release.md)。

## 本地开发

不走 Docker、直接在宿主机编译运行原生进程，可使用 `tools/runtime.py`（环境依赖与步骤见 [CONTRIBUTING.md](CONTRIBUTING.md) 和 [最小会话底座原生运行说明](docs/operations/minimal-agent-runtime.md)）：

```bash
# 编译各组件
python3 tools/runtime.py prepare

# 配置本机 PostgreSQL 与 32 字节以上的密钥后启动
export DATABASE_URL='postgres://localhost:5432/kikoteam_dev?sslmode=disable'
export KIKO_AUTH_SECRET='replace-with-at-least-32-bytes-secret-key'
export KIKO_ENGINE_TOKEN='replace-with-at-least-32-bytes-engine-token'
export KIKO_STORAGE_LOCAL_ROOT="$HOME/.kiko-dev"
python3 tools/runtime.py run
```

静态检查与测试与 GitHub Actions CI 共用同一套入口：

```bash
make lint                       # 全仓静态检查（Go / TS / OpenAPI / Workflows）
make lint COMPONENT=backend     # 检查单个组件
make check COMPONENT=backend    # 运行完整测试（需配置测试数据库 DSN，见 CONTRIBUTING.md）
```

如使用 AI 编码助手协作开发，可将其入口指向 [AGENTS.md](AGENTS.md) 与 [AI_RULES.md](AI_RULES.md)。

## 安全说明

当前版本的沙箱（`sandbox-runner` 与 `builtin-mcp`）是宿主机或容器内的持久目录加同运行账号子进程，**不提供操作系统级或容器级安全隔离**。AI 员工通过 Bash 工具执行的命令和脚本，与 `agent-engine` 进程拥有相同的文件系统与网络访问权限。

面向团队或公网部署前请阅读 [SECURITY.md](SECURITY.md) 与 [部署指南](docs/deployment.md)：

- 仅向受信任的内部成员开放具备代码与脚本执行能力的 AI 员工；
- 公网反向代理必须屏蔽 `/api/internal/v1/` 及 `/mcp/*` 内部路径；
- 启动后第一时间注册首个管理员账号，开放公网前先在平台管理配置邮件并开启注册邮箱验证。

## 文档导航

- [文档中心](docs/README.md) · [5 分钟快速上手](docs/getting-started.md) · [部署与配置指南](docs/deployment.md)
- [AI 员工、能力包、Skill 与 MCP 插件指南](docs/guides/employees-and-capabilities.md) · [渠道接入、自动化触发与人机协同指南](docs/guides/channels-and-collaboration.md)
- [设计与开发文档总索引](docs/design-index.md) · [安全模型与检查清单](SECURITY.md) · [参与贡献指南](CONTRIBUTING.md)

## 贡献者

<a href="https://github.com/unrealm-ai/kikoteam/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=unrealm-ai/kikoteam" />
</a>

欢迎通过 Issue 反馈问题或提交 Pull Request，提交前请阅读 [CONTRIBUTING.md](CONTRIBUTING.md) 与 [行为准则](CODE_OF_CONDUCT.md)。

## Star History

<a href="https://star-history.com/#unrealm-ai/kikoteam&Date">
 <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date&theme=dark" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date" />
   <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date" />
 </picture>
</a>

## 开源协议

本项目基于 [KIKO Open Source License](LICENSE)（Apache License 2.0 附加商业限制条款）开源：

- 允许个人学习研究、企业或组织内部自托管使用，以及为特定单一客户内部自用提供私有化部署与定制集成；
- 未经许可方书面商业授权，禁止将本项目或其衍生作品作为多租户 SaaS 或托管云服务对外商业化运营或售卖，且禁止移除或篡改前端工作台、管理界面与系统元数据中的 `KIKO`（`KikoTeam`）品牌标识、Logo 和版权声明。

第三方依赖与渠道商标归属见 [NOTICE](NOTICE) 及各组件目录下的 `THIRD_PARTY_NOTICES.md`。
