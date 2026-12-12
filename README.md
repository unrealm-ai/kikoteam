<h1 align="center">
  <a href="https://www.kikoteam.com/"><img src="web/public/brand/mark.svg" alt="KIKO" height="44" valign="middle" /></a>&nbsp; KIKO · KikoTeam
</h1>

<p align="center">
  <a href="https://github.com/unrealm-ai/kikoteam/stargazers"><img src="https://img.shields.io/github/stars/unrealm-ai/kikoteam?style=flat&amp;label=%E2%98%85&amp;color=159F73" alt="GitHub Stars" /></a>
  <a href="https://github.com/unrealm-ai/kikoteam/actions/workflows/images.yml"><img src="https://img.shields.io/github/actions/workflow/status/unrealm-ai/kikoteam/images.yml?style=flat&amp;label=images&amp;logo=githubactions&amp;logoColor=white" alt="Container Images CI" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache_2.0_with_Conditions-159F73?style=flat" alt="License: Apache 2.0 with Conditions" /></a>
  <a href="backend/go.mod"><img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&amp;logo=go&amp;logoColor=white" alt="Go 1.26+" /></a>
  <a href="web/package.json"><img src="https://img.shields.io/badge/Vue-3.5-4FC08D?style=flat&amp;logo=vuedotjs&amp;logoColor=white" alt="Vue 3.5" /></a>
  <img src="https://img.shields.io/badge/macOS%20%7C%20Linux%20%7C%20Docker-24292F?style=flat" alt="Supported platforms: macOS, Linux, Docker" />
</p>

<p align="center">
  <sub><b>简体中文</b> · <a href="README_EN.md">English</a></sub>
</p>

<h2 align="center">把岗位职责，配成团队的 AI 员工。</h2>

<p align="center">
  开源、可自托管。用你已有的 Codex 订阅或任意大模型 API，把岗位规范、Skill 与业务 MCP 装进专属 AI 员工。在 Web、飞书、钉钉或企业微信里直接派活——后台并行推进，做完主动回报，关键操作先问你拍板。
</p>

<h3 align="center">
  <a href="https://www.kikoteam.com/"><ins>在线体验 kikoteam.com</ins></a> &nbsp;·&nbsp;
  <a href="#快速开始"><ins>本地一键启动</ins></a> &nbsp;·&nbsp;
  <a href="https://www.kikoteam.com/templates/"><ins>浏览员工模板 →</ins></a>
</h3>

<p align="center">
  <img src="docs/assets/readme/preview-carousel.gif" alt="KIKO 界面预览：前台对话与后台任务并行、AI 员工广场、企业级 IM 接入、企业管理后台" width="960" />
</p>

## 核心特性

<table>
<tr>
<td width="50%" valign="middle">

### 边聊边做，多任务并行

前台主对话随时澄清需求，文件分析、资料检索与多步执行自动转入后台并行推进。任务运行期间照常聊天，可随时追加要求（`steer` 即时引导或排队）、中止或回放完整 Trace。

[核心概念](https://www.kikoteam.com/docs/core-concepts/) · [快速上手 →](https://www.kikoteam.com/docs/quickstart/)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/docs/core-concepts/"><img src="docs/assets/readme/chat-tasks.png" alt="前台主对话与右侧 11 条后台任务同屏并行推进" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### 先审批再动作，守住授权边界

关键节点主动暂停，向指定成员发起人工确认。同一对话同时跟进 `ORD-1042` 与 `ORD-1087` 两起紧急客诉，自动并行输出核查报告与安抚话术；在你拍板授权前，**只查数据、不动单据、不代发消息**，批准后沿原上下文续跑。

[待人工确认](https://www.kikoteam.com/docs/human-in-the-loop/) · [渠道与协同指南 →](docs/guides/channels-and-collaboration.md)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/docs/human-in-the-loop/"><img src="docs/assets/readme/case-parallel-orders.png" alt="急件客诉 ORD-1087 并行核查结果、可发话术与产物报告，等待人工授权决定" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### 驻扎飞书、钉钉、企业微信

通过飞书 WebSocket、钉钉 Stream 与企业微信智能机器人主动长连接接入，**无需暴露公网入站端口**。支持私聊、工作群 `@` 触发、通讯录同步与可控跨群历史共享，执行结果直达目标项目群。

[IM 渠道文档](https://www.kikoteam.com/docs/im-channels/) · [自动化触发 →](https://www.kikoteam.com/docs/automation-triggers/)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/docs/im-channels/"><img src="docs/assets/readme/im-channels.png" alt="飞书、企业微信、钉钉主动长连接配置、通讯录同步与群策略界面" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### AI 员工市场，一键上岗

内置 7 个开源精选岗位模板与 3 个交互样例场景，按行业、分类与多维标签快速筛选。点击即复制为独立员工副本，也可通过「KIKO 助手」对话式建岗，或把团队配置发布为工作区模板复用。

[模板市场](https://www.kikoteam.com/templates/) · [文档 →](https://www.kikoteam.com/docs/employee-market/)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/templates/"><img src="docs/assets/readme/market.png" alt="AI 员工市场：样例场景体验与按行业、分类、标签筛选官方精选岗位模板" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### 共享项目目录与真实产物交付

每个业务会话配备持久项目目录，直接上传文档、表格或素材，交给 AI 员工写脚本、做图表、出海报或剪辑短视频。交付文件自动沉淀归档，在右侧直接在线预览或下载原文件。

[平台概览](https://www.kikoteam.com/docs/overview/) · [5 分钟快速上手 →](docs/getting-started.md)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/docs/overview/"><img src="docs/assets/readme/task-artifacts.png" alt="内容运营编辑交付的品牌宣传海报与设计规范在线预览和下载界面" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### 版本化 Skill 技能库

把团队 SOP 打包成不可变版本的 Skill，让 AI 员工按固定方法论稳定交付。内置 12 个官方 Skill（周报汇总、Excel 合并与校验、账表对账、PPT 制作、PR 评审、视频剪辑等），支持 ZIP / GitHub / Markdown 导入自定义 Skill。

[Skill 与 MCP 指南](https://www.kikoteam.com/docs/skills-and-mcp/) · [详细文档 →](docs/guides/employees-and-capabilities.md)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/docs/skills-and-mcp/"><img src="docs/assets/readme/skills.png" alt="官方 Skill 技能库：12 个开箱即用的企业 SOP 工作方法包" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### MCP 业务插件生态

直连真实业务系统而非复制粘贴。内置官方 MCP 插件目录（飞书云文档、GitHub、腾讯会议纪要、钉钉待办、纷享销客 CRM、联网搜索、高德地图、A 股行情与官方文生图/文生视频），并支持接入任意远程 HTTP MCP（免认证 / API Key / Bearer / OAuth）。

[插件配置文档](https://www.kikoteam.com/docs/skills-and-mcp/) · [详细文档 →](docs/guides/employees-and-capabilities.md)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/docs/skills-and-mcp/"><img src="docs/assets/readme/plugins.png" alt="官方 MCP 插件生态：飞书云文档、GitHub、CRM、行情与联网搜索" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### 能力包分场景精细授权

把 Skill 与 MCP 组装为版本化能力包，按**私聊 / 群聊 / 触发器**三类场景分别限定可用范围，并在每轮执行前实时复核权限与账号状态；手动升级能力包版本不会中断正在运行的任务轮次。

[安全与治理](https://www.kikoteam.com/docs/security-governance/) · [安全说明 →](SECURITY.md)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/docs/security-governance/"><img src="docs/assets/readme/case-capability-packages.png" alt="AI 员工能力包按私聊、群聊、触发器分场景授权配置界面" width="100%" /></a>
</td>
</tr>
<tr>
<td width="50%" valign="middle">

### 企业管理后台与多模型治理

在一个后台统一管理平台账号、多协议模型池、官方模型代理、积分计费与成员/部门权限边界。所有模型 Key 与插件凭据均加密落库、接口永不回显。

[部署与配置](docs/deployment.md) · [在线文档 →](https://www.kikoteam.com/docs/self-hosted-deployment/)

</td>
<td width="50%">
  <a href="https://www.kikoteam.com/docs/self-hosted-deployment/"><img src="docs/assets/readme/admin-console.png" alt="企业管理后台：平台账户、官方模型、积分计费与全局策略" width="100%" /></a>
</td>
</tr>
</table>

**同样开箱即用：**

- **[复用已有 Codex 订阅](#快速开始)**：首次本地启动自动探测宿主机已登录的 Codex，确认后即可绑定工作区模型与 KIKO 助手；也支持自由接入 OpenAI、Anthropic、DeepSeek 等 API。
- **[定时任务与 Webhook 触发](https://www.kikoteam.com/docs/automation-triggers/)**：内置 Cron 定时巡检、固定提醒与 GitHub / 通用签名 Webhook 事件触发，严格幂等去重，7×24h 自动跟进业务变化。
- **[跨员工事项交接与看板](https://www.kikoteam.com/docs/human-in-the-loop/)**：复杂工作可在多位 AI 员工之间交接与复核验收，在三列事项看板与任务空间（TaskSpace）统一追踪全流程状态。
- **[沙箱文件与受管 Bash 工具](sandbox-runner/builtin-mcp/README.md)**：内置 11 个文件与受管 Bash 工具（`read` / `write` / `edit` / `grep` / `find` / `ls` 与 `bash_*`，支持 PTY），支持默认本机 `process` 模式与 rootless `podman` 容器隔离模式（[执行模式](sandbox-runner/docs/execution-modes.md)）。
- **[完整 Trace 回放与审计](docs/guides/channels-and-collaboration.md)**：记录每轮工具调用、任务状态、授权快照与主会话回报，支持随时定位排障与过程追溯。
- **[云端与自托管同源](https://www.kikoteam.com/docs/overview/)**：可在 [kikoteam.com](https://www.kikoteam.com/) 打开浏览器即刻体验，也可用本仓库完整源码在企业内网容器化自托管，凭据与业务数据留在自有环境。
- **[路线图与功能状态](docs/README.md#功能状态)**：本地 stdio 插件进程托管、群聊图片与语音理解正在持续推进中。

<details>
<summary>🎬 展开查看端到端交互动图与边聊边做工作台</summary>

<p align="center">
  <img src="docs/assets/demo-overview.gif" alt="KIKO 端到端使用流程预览：从市场选模板、委派任务、边聊边做并行执行到下载交付报告" width="960" />
  <br /><sub><b>端到端交互动图</b>（选模板 → 委派任务 → 边聊边做 → 下载交付报告）</sub>
</p>

<p align="center">
  <img src="docs/assets/readme/chat-workbench.png" alt="边聊边做工作台：对话中调用视频生成并与右侧共享项目目录树协同" width="960" />
  <br /><sub><b>边聊边做工作台</b>（前台沟通调版式、后台生成短视频并自动沉淀到共享项目目录）</sub>
</p>

</details>

---

## 支持的模型、渠道与生态

兼容主流大模型协议、复用本机 Codex 订阅，并内置企业办公渠道与 MCP 工具生态——**任何兼容 OpenAI / Anthropic 协议的模型网关或远程 HTTP MCP 都能直接接入**。

**模型与执行引擎**

<p>
  <kbd>Codex（本机订阅 &amp; API）</kbd> &nbsp;
  <kbd>OpenAI Responses</kbd> &nbsp;
  <kbd>OpenAI Chat Completions</kbd> &nbsp;
  <kbd>Anthropic Messages (Claude)</kbd> &nbsp;
  <kbd>DeepSeek</kbd> &nbsp;
  <kbd>Pi Runtime</kbd> &nbsp;
  <kbd>+ 任意兼容模型网关</kbd>
</p>

**办公渠道与自动触发**

<p>
  <kbd>Web 工作台</kbd> &nbsp;
  <kbd>飞书 (WebSocket)</kbd> &nbsp;
  <kbd>钉钉 (Stream)</kbd> &nbsp;
  <kbd>企业微信智能机器人</kbd> &nbsp;
  <kbd>Cron 定时巡检</kbd> &nbsp;
  <kbd>GitHub Webhook</kbd> &nbsp;
  <kbd>通用签名 Webhook</kbd>
</p>

**内置官方 MCP 插件与 Skill**

<p>
  <kbd>GitHub</kbd> &nbsp;
  <kbd>飞书云文档</kbd> &nbsp;
  <kbd>钉钉待办</kbd> &nbsp;
  <kbd>腾讯会议纪要</kbd> &nbsp;
  <kbd>纷享销客 CRM</kbd> &nbsp;
  <kbd>微信公众号草稿箱</kbd> &nbsp;
  <kbd>Tavily</kbd> &nbsp;
  <kbd>Exa</kbd> &nbsp;
  <kbd>智谱联网搜索</kbd> &nbsp;
  <kbd>高德地图</kbd> &nbsp;
  <kbd>A 股行情 / 同花顺</kbd> &nbsp;
  <kbd>官方文生图 / 文生视频</kbd> &nbsp;
  <kbd>12 个官方 SOP Skill</kbd> &nbsp;
  <kbd>+ 任意远程 HTTP MCP</kbd>
</p>

---

## 快速开始

### 在线体验 — 零部署

- **[打开 kikoteam.com](https://www.kikoteam.com/)** — 直接在浏览器中使用，内置 3 个样例体验场景与官方精选岗位模板，工作区数据独立隔离。

### 开源自托管 — macOS、Linux

准备 **Docker Engine + Docker Compose v2** 与空闲的 `18080` 端口（无需在宿主机安装 Go、Node.js、Python 或 PostgreSQL；未装 Docker 时 `./start.sh` 会提供官方源安装引导）：

```bash
git clone https://github.com/unrealm-ai/kikoteam.git
cd kikoteam
./start.sh
```

首次运行会初始化 `.env` 和随机密钥，启动服务、迁移数据库并同步官方目录。仅在本地回环部署且数据库没有账号时，`./start.sh` 会创建 `kiko` 管理员和第一个工作区，打开浏览器并自动登录。无法打开浏览器时，可访问 **`http://localhost:18080`**，用 `kiko@localhost` 和初始密码 `kikoadmin` 登录。此初始密码只适用于本地部署。

如果本机 Codex 已登录且可用，工作台会询问是否让 KIKO 助手使用它。确认后才把模型加入工作区并绑定助手；拒绝不创建模型。也可以到「**资源库 → 模型**」手动添加和测试模型，再从「**AI 员工市场**」创建员工。已有账号时，`./start.sh` 不创建账号、不自动登录，也不探测本地 Codex。

<details>
<summary>常用管理命令（<code>./start.sh</code>）</summary>

| 命令 | 说明 |
| --- | --- |
| `./start.sh` / `./start.sh up` | 使用当前本地代码构建并启动 |
| `./start.sh --update` | 快进拉取当前分支上游更新后再构建启动 |
| `./start.sh status` | 查看各容器运行与健康检查状态 |
| `./start.sh logs` | 查看本项目各容器的退出码、OOM、重启次数、当前错误分类、近期停止事件和服务日志 |
| `./start.sh down` | 停止容器（保留数据库卷与 `~/.kiko` 工作目录） |

</details>

> 完整上手教程与故障排查见 **[5 分钟快速上手](docs/getting-started.md)**；生产环境多副本 `backend`、主备热切 `event-hub`、Nginx 内部路由屏蔽规则与全量环境变量见 **[部署与环境变量配置指南](docs/deployment.md)**。

### 容器镜像

每次推送到 `main`，[GitHub Actions](.github/workflows/images.yml) 都会构建并验收以下 `linux/amd64` 镜像并发布至 GHCR：

| GHCR 镜像 | 内容 |
| --- | --- |
| `ghcr.io/unrealm-ai/kikoteam/backend` | Backend 服务与 Web 前端静态资源 |
| `ghcr.io/unrealm-ai/kikoteam/event-hub` | Event Hub 服务与内嵌 PostgreSQL 迁移 |
| `ghcr.io/unrealm-ai/kikoteam/agent-engine` | Agent Engine、Pi / Codex 运行时、内置 rootless Podman、Sandbox Runner 与 builtin-mcp |
| `ghcr.io/unrealm-ai/kikoteam/sandbox` | Podman 模式专用的独立 Sandbox Runner 与 builtin-mcp 工具镜像 |

```bash
docker pull ghcr.io/unrealm-ai/kikoteam/backend:latest
```

<details>
<summary>镜像标签与发布规范</summary>

- 每次验收通过后按完整 SHA 与 7 位短 SHA 发布，`main` 顶端同步更新 `latest` 与 `backend:verified-deploy`。
- 需要固定版本时，对已合入 `main` 的提交推送 Git 标签（如 `v1.2.3`）即可发布不可变版本镜像。
- Mac 上运行 `./start.sh` 默认从源码构建本机镜像；详见 [镜像发布规范](docs/spec/tagged-multiarch-release.md)。

</details>

> [!IMPORTANT]
> **沙箱与安全提示**：默认的 `process` 模式使用 Engine 账号运行工具；设置 `KIKO_SANDBOX_MODE=podman` 并重启 Engine 后，新旧会话都在各自 Environment 的 rootless 容器中执行工具。部署配置与隔离范围见 **[执行模式](sandbox-runner/docs/execution-modes.md)** 和 **[安全说明（SECURITY.md）](SECURITY.md)**。

---

## 架构与开发

- **技术栈**：Vue 3.5 + TypeScript + Naive UI · Go 1.26+ · Pi（`pi --mode rpc`）& Codex 运行时 + Node.js 24+ · PostgreSQL 16+（Goose 自动迁移 & Advisory Lock 选主）· 本地存储 / S3 兼容对象存储。

### 组件地图

| 组件 | 技术与形态 | 职责 |
| --- | --- | --- |
| [web](web/README.md) | Vue 3 + TypeScript，随 `backend` 发布 | AI 员工工作台、任务与事项看板、资源库与控制台 |
| [backend](backend/README.md) | Go，公网唯一入口（可多副本） | 账号与权限、资源与能力包、Engine 调度、Session 分配与内部 MCP |
| [event-hub](event-hub/README.md) | Go，PostgreSQL Advisory Lock 全局单活 | 自动执行数据库迁移、维护 IM 长连接、定时触发与结果投递 |
| [agent-engine](agent-engine/README.md) | Go，可多实例 | 托管每个活跃会话的 Pi / Codex 运行时进程、装配 Skill/MCP 与历史 |
| [sandbox-runner](sandbox-runner/README.md) | Go + TypeScript [builtin-mcp](sandbox-runner/builtin-mcp/README.md) | 管理会话工作目录与工具进程，暴露文件与受管 Bash 工具 |

<details>
<summary>查看整体架构图</summary>

![KIKO 平台架构图](docs/architecture/assets/architecture-sketch-v5.png)

更多架构细节见 [整体架构速览](docs/architecture/README.md) · [领域模型](docs/architecture/domain-model.md) · [会话生命周期](docs/architecture/conversation-lifecycle.md)。

</details>

想要参与贡献或在本地原生联调？请参阅 **[CONTRIBUTING.md](CONTRIBUTING.md)** 与 **[最小会话底座运行说明](docs/operations/minimal-agent-runtime.md)**（支持 `tools/runtime.py` 原生多进程联调与 `make lint` / `make check` 验收）。使用 AI 编码助手协作开发时，可直接将其入口指向 [AGENTS.md](AGENTS.md) 与 [AI_RULES.md](AI_RULES.md)。

---

## 社区与支持

- **官方站点与模板**：访问 **[kikoteam.com](https://www.kikoteam.com/)** 在线体验，或浏览 **[AI 员工模板市场](https://www.kikoteam.com/templates/)**。
- **文档与博客**：查阅 **[在线文档](https://www.kikoteam.com/docs/)**、**[官方博客](https://www.kikoteam.com/blog/)** 或仓库 **[文档中心](docs/README.md)**（[设计与开发索引](docs/design-index.md)）。
- **反馈与建议**：遇到问题或需要新能力？欢迎在 **[GitHub Issues](https://github.com/unrealm-ai/kikoteam/issues)** 提交反馈与讨论。
- **行为准则与安全**：提交贡献前请阅读 **[行为准则](CODE_OF_CONDUCT.md)**，安全边界与披露流程见 **[SECURITY.md](SECURITY.md)**。
- **支持我们**：如果 KIKO 对你的团队有帮助，欢迎给仓库点个 **[Star](https://github.com/unrealm-ai/kikoteam)** 持续关注更新。

<a href="https://github.com/unrealm-ai/kikoteam/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=unrealm-ai/kikoteam" alt="KIKO Contributors" />
</a>

<p align="center">
  <a href="https://star-history.com/#unrealm-ai/kikoteam&Date">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date&theme=dark" />
      <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date" />
      <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date" width="880" />
    </picture>
  </a>
</p>

## 开源协议

本项目基于 **[KIKO Open Source License（Apache License 2.0 附加商业限制条款）](LICENSE)** 开源：允许个人学习研究、企业内部自托管以及为单一客户内部自用提供私有化部署；未经书面授权，禁止作为多租户 SaaS / 托管云对外商业运营，且禁止移除或篡改 `KIKO`（`KikoTeam`）品牌标识与版权声明。第三方许可声明见 [NOTICE](NOTICE)。
