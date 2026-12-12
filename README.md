<div align="center">
  <h1><img src="web/public/brand/mark.svg" alt="KIKO" height="36" align="absmiddle" />&nbsp; KIKO · KikoTeam</h1>
  <p>开源企业级 AI 员工平台，把岗位职责、Skill 工作方法与业务 MCP 工具配置成团队专属「AI 员工」，在 Web 与飞书、钉钉、企业微信中随时协作。</p>
  <p>用你已有的 Codex 订阅，召唤一个能接单、会跟进、做完主动回报的 AI 员工。</p>
  <p><b>简体中文</b> · <a href="README_EN.md">English</a></p>
  <p>
    <a href="https://www.kikoteam.com/">官方站点</a> ·
    <a href="https://www.kikoteam.com/docs/">在线文档</a> ·
    <a href="https://www.kikoteam.com/blog/">官方博客</a> ·
    <a href="#截图预览">截图预览</a> ·
    <a href="#真实案例">真实案例</a> ·
    <a href="#快速开始">快速开始</a> ·
    <a href="docs/deployment.md">部署文档</a> ·
    <a href="docs/README.md">文档中心</a> ·
    <a href="https://github.com/unrealm-ai/kikoteam/issues">反馈讨论</a>
  </p>
  <p>
    <a href="https://github.com/unrealm-ai/kikoteam/actions/workflows/images.yml"><img alt="Images" src="https://img.shields.io/github/actions/workflow/status/unrealm-ai/kikoteam/images.yml?label=images&labelColor=black&logo=githubactions&logoColor=white&style=flat-square" /></a>
    <a href="https://github.com/unrealm-ai/kikoteam/graphs/contributors"><img alt="Contributors" src="https://img.shields.io/github/contributors/unrealm-ai/kikoteam?color=c4f042&labelColor=black&style=flat-square" /></a>
    <a href="https://github.com/unrealm-ai/kikoteam/stargazers"><img alt="Stars" src="https://img.shields.io/github/stars/unrealm-ai/kikoteam?logo=github&style=flat-square" /></a>
    <a href="https://github.com/unrealm-ai/kikoteam/network/members"><img alt="Forks" src="https://img.shields.io/github/forks/unrealm-ai/kikoteam?style=flat-square" /></a>
    <a href="https://github.com/unrealm-ai/kikoteam/issues"><img alt="Issues" src="https://img.shields.io/github/issues/unrealm-ai/kikoteam?style=flat-square" /></a>
    <br />
    <a href="backend/go.mod"><img alt="Go" src="https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white&style=flat-square" /></a>
    <a href="web/package.json"><img alt="Vue" src="https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vuedotjs&logoColor=white&style=flat-square" /></a>
    <a href="sandbox-runner/builtin-mcp/package.json"><img alt="Node.js" src="https://img.shields.io/badge/Node.js-24+-339933?logo=nodedotjs&logoColor=white&style=flat-square" /></a>
    <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/License-Apache_2.0_with_Conditions-blue?style=flat-square" /></a>
  </p>
</div>

## 版本说明

- **在线体验**：[kikoteam.com](https://kikoteam.com) — 打开浏览器即可使用，工作区数据独立隔离。
- **开源自托管**：本仓库提供完整源码，支持 `./start.sh` 一键本地运行或企业内网容器化部署，模型凭据与业务数据留在自有环境。

## 截图预览

以下界面均截取自线上真实环境 [kikoteam.com](https://kikoteam.com)，自动轮播展示 **前台对话与后台任务并行 · AI 员工广场 · 企业级 IM 接入 · 企业管理后台**：

<p align="center">
  <img src="docs/assets/readme/preview-carousel.gif" alt="KIKO 界面轮播预览：前台沟通与后台任务并行、AI 员工广场、企业级 IM 接入、企业管理后台" width="100%" />
</p>

<details>
<summary>🔍 展开查看各场景高清静图与端到端交互动图</summary>

<table>
  <tr>
    <td align="center">
      <img src="docs/assets/readme/chat-tasks.png" alt="前台沟通与后台任务并行" />
      <br /><sub><b>前台对话 + 后台任务区同屏</b>（持续沟通不阻塞，多任务并行推进）</sub>
    </td>
    <td align="center">
      <img src="docs/assets/readme/market.png" alt="AI 员工广场与样例场景体验" />
      <br /><sub><b>AI 员工广场</b>（样例场景体验 + 分类 / 行业 / 标签筛选）</sub>
    </td>
  </tr>
  <tr>
    <td align="center">
      <img src="docs/assets/readme/im-channels.png" alt="企业级 IM 主动长连接接入" />
      <br /><sub><b>企业级 IM 接入</b>（飞书 / 企业微信 / 钉钉长连接、群历史与通讯录同步）</sub>
    </td>
    <td align="center">
      <img src="docs/assets/readme/admin-console.png" alt="企业管理后台与官方模型计费" />
      <br /><sub><b>企业管理后台</b>（平台账户、官方模型、积分计费与全局策略）</sub>
    </td>
  </tr>
  <tr>
    <td align="center">
      <img src="docs/assets/readme/skills.png" alt="官方 Skill 技能库" />
      <br /><sub><b>官方 Skill 技能库</b>（12 个开箱即用的企业 SOP 工作方法包）</sub>
    </td>
    <td align="center">
      <img src="docs/assets/readme/plugins.png" alt="官方 MCP 插件生态" />
      <br /><sub><b>官方 MCP 业务插件</b>（飞书云文档、GitHub、CRM、行情与联网搜索）</sub>
    </td>
  </tr>
</table>

<p align="center">
  <img src="docs/assets/demo-overview.gif" alt="KIKO 使用流程预览：从市场选模板、委派任务、边聊边做并行执行到下载交付报告" width="100%" />
  <br /><sub><b>端到端交互动图</b>（选模板 → 委派任务 → 边聊边做 → 下载报告）</sub>
</p>

</details>

## 真实案例

<details>
<summary><strong>🎨 案例一：内容运营编辑 — 一句话交付品牌宣传海报与短视频</strong></summary>

- **委派方式**：在「内容运营编辑」对话中直接输入「为 `kikoteam.com` 制作 1080×1080 朋友圈/企微品牌亮相海报」与「制作宣传短视频」。
- **后台交付**：后台任务自动核验官网文案与品牌色，263.9 秒内交付 3 份可下载产物（海报原图 `kiko_debut_poster_1080x1080.png`、缩略图与设计规范 `kiko_debut_poster_spec.md`）；同一会话中调用 `generate_video` 生成 10 秒竖版宣传短片写入 `project/outputs/videos/`。
- **体验亮点**：前台随时沟通改版式、改比例，耗时制作与成果文件沉淀全部在后台与共享目录完成，随时在线预览或下载原文件。

<table>
  <tr>
    <td align="center"><img src="docs/assets/readme/chat-workbench.png" alt="边聊边做工作台与共享项目文件" /><br /><sub><b>对话中调用视频生成 + 共享项目目录</b></sub></td>
    <td align="center"><img src="docs/assets/readme/task-artifacts.png" alt="后台任务与海报产物在线预览" /><br /><sub><b>后台任务产物在线预览与下载</b></sub></td>
  </tr>
</table>

</details>

<details>
<summary><strong>⚡ 案例二：并行处理两单紧急客诉 — 自动核查、生成话术并严守授权边界</strong></summary>

- **委派方式**：同一对话中同时跟进 `ORD-1042`（驿站代收丢件）与 `ORD-1087`（发错型号且客户明早活动急用）两起客诉。
- **后台交付**：拆分为两条独立后台任务并行执行（分别用时 `19.8s` 与 `46.8s`），核实发货记录后自动产出核查报告 `ORD-1087_case_report.md` 以及可直接发给客户的安抚话术。
- **体验亮点**：AI 严格守住授权边界——**未获批准前只查数据、不动单据、不代发消息**，列出「换货（路径 A）/ 退回+补发（路径 B）」交由人工拍板后，在底部输入框即可直接接续执行。

<p align="center">
  <img src="docs/assets/readme/case-parallel-orders.png" alt="急件客诉 ORD-1087 并行核查结果、可发话术与产物报告" width="96%" />
</p>

</details>

<details>
<summary><strong>🛡️ 案例三：能力包分场景授权 — 精细隔离私聊、群聊与自动触发边界</strong></summary>

- **配置方式**：为「内容运营编辑」挂载基础交付、智谱联网搜索、Exa 公开资料检索等 4 个版本化能力包（`v1`）。
- **权限控制**：每个能力包独立限定**私聊 / 群聊 / 触发器**三类场景的可用范围，并在每轮执行前实时复核权限与账号状态；手动升级能力包版本不会中断正在运行的任务轮次。

<p align="center">
  <img src="docs/assets/readme/case-capability-packages.png" alt="AI 员工能力包与分场景授权配置界面" width="96%" />
</p>

</details>

## 功能列表

<details>
<summary><strong>🤖 AI 员工与模板市场</strong> — 从官方模板一键建岗，沉淀并复用团队配置</summary>
<ul>
  <li>内置 7 个官方岗位模板（经营数据分析师、会议跟进专员、客户跟进助理、内容运营编辑、用户反馈分析师、研发交付助理、行情简报员）与 3 个样例体验场景，支持按分类、行业与标签筛选</li>
  <li>支持通过「KIKO 助手」对话式建岗，或自定义岗位职责、绑定模型与能力包并发布为工作区模板复用</li>
  <li>模板创建采用独立副本，后续修改互不干扰</li>
</ul>
</details>

<details>
<summary><strong>💬 边聊边做与后台任务</strong> — 前台持续沟通，耗时工作转入后台并行执行</summary>
<ul>
  <li>前台主对话负责澄清需求与同步进度，文件处理、多步分析与工具调用自动转入后台任务</li>
  <li>任务运行期间可照常聊天，也支持运行中追加补充要求（即时引导或排队）、随时停止、归档与 Trace 回放</li>
  <li>每个业务会话配备持久项目目录，支持上传附件、读写检索、运行脚本以及产物在线预览与下载</li>
</ul>
</details>

<details>
<summary><strong>📱 办公渠道与自动触发</strong> — 深度接入飞书、钉钉、企业微信，7×24h 主动推进</summary>
<ul>
  <li>飞书（WebSocket）、钉钉（Stream）、企业微信智能机器人走主动长连接，<strong>无需暴露公网入站端口</strong></li>
  <li>支持私聊与工作群协作、跨群历史共享，执行结果直达目标项目群</li>
  <li>内置 Cron 定时巡检、固定提醒与 GitHub / 通用签名 Webhook 事件触发，自动跟进业务变化</li>
</ul>
</details>

<details>
<summary><strong>🤝 人机协同与多员工接力</strong> — 关键决策人工把关，复杂流程跨岗位闭环</summary>
<ul>
  <li>AI 员工遇到关键节点可向指定成员发起人工确认，答复后沿原上下文自动续跑</li>
  <li>支持跨 AI 员工事项交接与复核验收，在三列事项看板统一追踪全流程状态</li>
</ul>
</details>

<details>
<summary><strong>🧩 Skill 技能与 MCP 插件生态</strong> — 按团队 SOP 干活，直连真实业务系统</summary>
<ul>
  <li>内置 12 个官方 Skill（周报汇总、Excel 合并与校验、账表对账、汇报 PPT 制作、GitHub PR 评审、视频剪辑等），支持通过 ZIP / GitHub / Markdown 导入自定义 Skill</li>
  <li>内置官方插件目录（GitHub、Tavily、Exa、智谱搜索、飞书云文档、腾讯会议纪要、钉钉待办、纷享销客 CRM、高德地图、A 股行情，以及官方文生图 / 文生视频），并支持接入任意远程 HTTP MCP（免认证 / API Key / Bearer / OAuth）</li>
  <li>沙箱内置 11 个文件与受管 Bash 工具（<code>read</code> / <code>write</code> / <code>edit</code> / <code>grep</code> / <code>find</code> / <code>ls</code> 与 <code>bash_*</code>）</li>
</ul>
</details>

<details>
<summary><strong>🔐 多模型接入与权限边界</strong> — 主流大模型自由切换，按成员与场景精细授权</summary>
<ul>
  <li>兼容 OpenAI Chat Completions、OpenAI Responses、Anthropic Messages 协议（支持 DeepSeek、OpenAI、Claude 等）</li>
  <li>支持成员 / 部门黑白名单与跨群共享控制，并可按私聊、群聊、触发器三个场景分别限定可用工具</li>
  <li>模型 Key 与插件凭据加密落库、接口永不回显，支持官方模型代理与积分结算</li>
</ul>
</details>

> 🚧 **规划中**：容器化强隔离沙箱、本地 stdio 插件进程托管、群聊图片与语音理解（详细进度见 [功能状态](docs/README.md#功能状态)）。

## 技术栈

- **前端**：Vue 3.5 + TypeScript + Vite + Naive UI
- **后端与调度**：Go 1.26+（Backend / Event Hub / Agent Engine / Sandbox Runner）
- **执行运行时**：Pi（`pi --mode rpc`）+ Node.js 24+（TypeScript Builtin MCP）
- **数据与存储**：PostgreSQL 16+（Goose 自动迁移 & Advisory Lock 选主）+ 本地存储 / S3 兼容对象存储
- **办公集成**：飞书 WebSocket / 钉钉 Stream / 企业微信智能机器人长连接

## 快速开始

在 **macOS** 或 **Linux** 上准备 **Docker Engine + Docker Compose v2** 与空闲的 `18080` 端口（无需在宿主机安装 Go、Node.js、Python 或 PostgreSQL；未装 Docker 时 `./start.sh` 会提供官方源安装引导）：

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
| `./start.sh logs` | 查看本项目各容器的退出码、OOM、重启次数和当前错误分类、近期停止事件和服务日志 |
| `./start.sh down` | 停止容器（保留数据库卷与 `~/.kiko` 工作目录） |

</details>

> 完整上手教程与故障排查见 **[5 分钟快速上手](docs/getting-started.md)**。

## 自部署指南

生产环境支持多副本 `backend`、主备热切 `event-hub` 与多实例 `agent-engine`，完整拓扑、Nginx 反向代理内部路由屏蔽规则与全量环境变量见 **[部署与环境变量配置指南](docs/deployment.md)**。

### 容器镜像

每次推送到 `main`，[GitHub Actions](.github/workflows/images.yml) 都会构建并验收以下 `linux/amd64` 镜像并发布至 GHCR：

| GHCR 镜像 | 内容 |
| --- | --- |
| `ghcr.io/unrealm-ai/kikoteam/backend` | Backend 服务与 Web 前端静态资源 |
| `ghcr.io/unrealm-ai/kikoteam/event-hub` | Event Hub 服务与内嵌 PostgreSQL 迁移 |
| `ghcr.io/unrealm-ai/kikoteam/agent-engine` | Agent Engine、Pi 运行时、Sandbox Runner 与 builtin-mcp |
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
> 默认的 `process` 模式使用 Engine 账号运行工具。设置 `KIKO_SANDBOX_MODE=podman` 并重启 Engine 后，新旧会话都在各自 Environment 的 rootless 容器中执行工具。部署配置和隔离范围见[执行模式](sandbox-runner/docs/execution-modes.md)和[安全说明](SECURITY.md)。

## 架构与本地开发

### 组件地图

| 组件 | 技术与形态 | 职责 |
| --- | --- | --- |
| [web](web/README.md) | Vue 3 + TypeScript，随 `backend` 发布 | AI 员工工作台、任务与事项看板、资源库与控制台 |
| [backend](backend/README.md) | Go，公网唯一入口（可多副本） | 账号与权限、资源与能力包、Engine 调度、Session 分配与内部 MCP |
| [event-hub](event-hub/README.md) | Go，PostgreSQL Advisory Lock 全局单活 | 自动执行数据库迁移、维护 IM 长连接、定时触发与结果投递 |
| [agent-engine](agent-engine/README.md) | Go，可多实例 | 托管每个活跃会话的 `pi --mode rpc` 进程、装配 Skill/MCP 与历史 |
| [sandbox-runner](sandbox-runner/README.md) | Go + TypeScript [builtin-mcp](sandbox-runner/builtin-mcp/README.md) | 管理会话工作目录与工具进程，暴露文件与受管 Bash 工具 |

<details>
<summary>查看整体架构图</summary>

![KIKO 平台架构图](docs/architecture/assets/architecture-sketch-v5.png)

更多架构细节见 [整体架构速览](docs/architecture/README.md) · [领域模型](docs/architecture/domain-model.md) · [会话生命周期](docs/architecture/conversation-lifecycle.md)。

</details>

本地源码开发、原生进程联调（`tools/runtime.py`）与 `make lint` / `make check` 验收流程见 **[参与贡献指南](CONTRIBUTING.md)** 与 **[最小会话底座运行说明](docs/operations/minimal-agent-runtime.md)**。使用 AI 编码助手协作开发时，可直接将其入口指向 [AGENTS.md](AGENTS.md) 与 [AI_RULES.md](AI_RULES.md)。

## 文档导航

- **快速上手**：[文档中心](docs/README.md) · [5 分钟快速上手](docs/getting-started.md)
- **使用指南**：[AI 员工、Skill 与 MCP 插件](docs/guides/employees-and-capabilities.md) · [渠道接入、自动触发与人机协同](docs/guides/channels-and-collaboration.md)
- **部署安全**：[部署与环境变量配置](docs/deployment.md) · [安全模型与安全清单](SECURITY.md)
- **二次开发**：[参与贡献指南](CONTRIBUTING.md) · [设计与开发文档索引](docs/design-index.md)

## 贡献者

欢迎提交 Issue 和 Pull Request！提交前请阅读 [CONTRIBUTING.md](CONTRIBUTING.md) 与 [行为准则](CODE_OF_CONDUCT.md)。

<a href="https://github.com/unrealm-ai/kikoteam/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=unrealm-ai/kikoteam" alt="Contributors" />
</a>

## Star History

<a href="https://star-history.com/#unrealm-ai/kikoteam&Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date&theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date" />
    <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=unrealm-ai/kikoteam&type=Date" />
  </picture>
</a>

## 开源协议

本项目基于 **[KIKO Open Source License（Apache License 2.0 附加商业限制条款）](LICENSE)** 开源：允许个人学习研究、企业内部自托管以及为单一客户内部自用提供私有化部署；未经书面授权，禁止作为多租户 SaaS / 托管云对外商业运营，且禁止移除或篡改 `KIKO`（`KikoTeam`）品牌标识与版权声明。第三方许可声明见 [NOTICE](NOTICE)。
