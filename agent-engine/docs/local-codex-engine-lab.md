# 本机 Codex Engine 实验（不得用于部署）

Pi 仍是默认执行引擎。同一个 Engine 可以同时运行 Pi 和 Codex 员工，不再有全局实验开关。普通模型（含 Responses）默认 Pi；本地登录 Codex 固定 Codex；新建兼容的 Responses 配置时可以选 Codex。员工创建时从模型继承且锁定引擎。API 模型只能换同引擎的 API 模型。本机登录 Codex 员工不能换任何模型，模型设置也不能改既有本机登录配置的 Model ID；需要其他模型时新建配置和员工。已有会话继续使用原快照，不迁移原生历史，不自动回退。

| 执行引擎 | 可选协议或连接方式 | 状态 |
| --- | --- | --- |
| Pi | Chat Completions、Responses、Anthropic Messages | 默认 |
| Codex | Responses API、本地 Codex 登录（无需模型 API Key） | 需连接经过隔离的本机 App Server |
| Claude Code | Anthropic Messages | 预留，不开放 |

兼容矩阵由 Backend 的 `harness_config.go` 维护。Event Hub 启动迁移 149–151 给现有模型和员工补上字段（148 仍是 main 的 Bash 回执队列）：已有正式模型和员工默认 Pi。迁移只执行一次，重启不覆盖。系统默认模型仍只从 Pi 选择。工作区 Responses 使用已授权 API 凭据，平台 Responses 经现有平台模型代理计费。本机登录仅能由工作区单独配置，不走积分代理；可以由多个工作区共用一个已登录的宿主 App Server，各自保留模型记录、原生 thread、Runner 项目及 MCP 授权。旧实验数据不作兼容，用新测试库。Codex 首版允许异步压缩与工具搜索降级，Pi 不变，不能降低工具授权。Responses 配置页的测试验证模型 API，不能替代 Codex 完整业务端到端测试。

## 本机复现

在 Mac 上构建 Backend、Event Hub、Engine、Runner、Web 和 Runner builtin MCP，再用 `agent-engine/tools/start-local-codex-lab.sh` 启动。脚本绑定回环端口及独立 PostgreSQL，不重用 Pi 环境数据库；用受保护的临时 Codex home 和本机已有登录，退出时清除临时认证文件。不能把这个临时栈用于发布，也不能把 Mac 登录文件挂进容器。

- `local-codex-engine-lab.cjs`：模型绑定、会话和工作区隔离、Runner 文件、Engine 重启、任务会话、停止。
- `local-codex-workspace-e2e.cjs`：Chrome 工作区模型配置和真实主聊、任务卡、后台回告、附件和 Bash 完成回执。与上一个脚本使用相同的 `KIKO_LAB_DIR`、`KIKO_LAB_BASE`、`KIKO_PLAYWRIGHT`；可用 `KIKO_LAB_EXTENDED=1` 运行上传、续办和触发器扩展用例。
- Codex 主聊与 Pi 使用相同的静态 Runner 目录和获准的 Manager 业务工具；只有真的调用 Runner 工具才等沙箱并打开当前轮的窗口。Bash 完成照常走系统回执，不因需要唤醒原任务而提前依赖 Runner 就绪。只有 Manager 受理并关联到当前输入的回执，才会用当前固定版本的 App Server 将回执以 developer 角色写入原 thread。已在运行的 thread 重新连接未必应用新的线程指令，不能靠覆盖提示词标记来源。用户写出的同名标签不能改变来源或权限。

针对 Responses，可用独立、无登录的 Codex App Server（配置 `KIKO_RESPONSES_CODEX_WS_URL/TOKEN`）运行 `go test ./internal/codexlab -run TestAppServerResponsesProvider -v`，它只请求本机模拟服务器，不调用真实提供商。MCP 仍限定当前已授权的本机目录；人工确认发起、跨员工经办/验收等未适配能力不开放。测试脚本此处只用于本地验证，不可用来部署。

## 本地 Docker 拓扑

默认 Compose 不启动 Codex。要启用两条线路，使用 `docker compose -f compose.yaml -f deploy/local/compose.codex.yaml`，并沿用本地启动器的 Compose 环境变量和数据目录。只做本地开发，不用于公开部署。

- **本机登录**：宿主机用独立的 `CODEX_HOME` 登录，启动带 capability-token 的 App Server（示例端口 4186），容器的 Backend 和 Engine 使用同一组 `KIKO_LOCAL_CODEX_WS_URL=ws://host.docker.internal:4186/` 和 `KIKO_LOCAL_CODEX_WS_TOKEN`。设置 `KIKO_LOCAL_CODEX_WORK_ROOT` 为宿主机上预先创建的空、私有目录。不要将宿主机登录文件挂进容器。
- **Responses API**：overlay 在 Engine 容器的 loopback 启动独立 App Server（4187），使用容器自己的持久化目录 `KIKO_CODEX_API_STATE_DIR` 和独立随机 `KIKO_RESPONSES_CODEX_WS_TOKEN`。API 密钥通过现有模型配置按调用传递，不写入 Codex 登录文件。该 App Server 端口不对宿主机发布。没有配置该连接时，API 员工明确失败，不从宿主机订阅兜底。
- **MCP**：overlay 把独立工具桥仅发布给宿主机 loopback（默认 4188）；对容器内使用 4188。桥只接收 Engine 已登记的不可猜测轮次地址，固定目标和原有授权，不开放通用转发；轮次结束注销地址。业务服务的原有权限复核保留。Docker Desktop 的宿主机连接依赖 `host.docker.internal`；不支持该路径的部署不能直接套用。
- **历史**：已有会话使用原模型快照和对应 App Server。API 员工换模型后新会话使用新配置；不移动已有 thread，不在失败时切换线路。

## 逐轮权限：保留需求，建议简化实现（未在实验中改业务授权）

- 保存四层边界：**会话可见性**、**本轮动作范围**、**调用时的对象级授权**、**终止后的执行窗口**。同一群不同发言人权限可以不同；回报、确认及整改不能升格为普通写入。一次 Tool Search 命中、已挂载的目录、模型声明的 actor 都不是授权。
- 可以按「普通对话 / 任务 / 回报 / 确认 / 整改」及能力版本复用工具目录和长期连接，不需要普通每轮物理重挂相同 MCP 或用每轮目录发现代替执行授权。敏感读和写在网关按实时授权复核；纯计算不必每次查库。
- 复用连接不等于复用权。Engine 将 actor、渠道、Session、Input、Turn、assignment generation 绑定给调用，迟到调用不能借当前轮效力。纯转发代理若只能读取“当前轮”且看不到来自哪轮，不能承担这项绑定。
- 不用“Pi 的同批工具结构”定义产品。真正的约束是：审批范围内不能提前写，终态/交接后旧执行不能写，结果未知不能重试副作用；用业务事务、幂等键与封窗落实。确实要求同批原子判定的功能必须验证整批证据，未做到就不开放。

## 把轮中回复发回原主对话

2026-12-08 在 macOS 单独运行 Codex CLI 0.174.0 的 App Server，使用已登录的 `gpt-6.2-sol` 做了四个隔离样本，不经过 KIKO 投递：三个工具任务都先产生完整的 `commentary`，普通短问答只产生 `final_answer`。一条 8 秒命令执行期间，用 `turn/steer` 加一条无关算术题；约 1.8 秒后收到了答复段，当时命令还在跑。最终段只报原任务结果，没有重复算术答案。这不是对所有模型、工具阻塞点或真实渠道的保证。

- 在 Codex 适配器读取 `item/completed` 的 `agentMessage`。仅把完整、可向用户展示的 `phase=commentary` 转成与 Pi 共用的 KIKO 主对话轮中回复事件；按原始 thread／turn／item 去重。不把 `agentMessage/delta` 逐字发给 IM，不把推理、计划、命令输出或工具内文当回复。`partial_answer`、未提供 phase、受审核抑制的文字都不能假定为 commentary；保留现有收尾行为并分别补回归。
- 锚定原主对话、当前轮和可信已进入上下文的发言人；同一作者的 steer 可跟随新消息，不承接别人的群聊权限。停止、撤权、归档以后按已有发送规则检查；后台、触发、受限确认、系统回告不走这条自动发出路径。
- `final_answer` 继续走现有轮末回复、附件和回告；完整原有轮中段落不再拼回结尾，保留新结果和失败信息。不恢复 `reply_now` 工具。不因没有轮中文字而自动替模型编回复。
- 当前实现限已授权的普通主聊：完整 commentary 经 KIKO 中间消息事件投递；原生最终段仍走轮末投递。未标 phase 的旧模型行为保留，片段、推理与后台 commentary 不直接发给用户。Web 浏览器用例核对普通聊天中的真实中间消息；飞书、钉钉和企微须分别实测，不因共享投递路径而记为已验收。

## 当前兼容边界

- 保留平台业务 MCP：普通主聊与后台执行任务卡、Runner 文件与 Bash、受当前轮范围约束的附件和主动回告。任务卡字段复用同一份 JSON 契约。只选已知平台工具及本轮签发的路径，不从 Pi 或 Codex 个人配置继承工具。
- 暂不开放依赖 Pi 专用事务和停稳边界的发起人工确认、退回整改及跨员工交接；不给 Codex 原生审批弹窗或 Shell 代替。Pi 异步压缩、专用工具搜索、Skill / 三方插件自动装配暂不对齐。付费媒体和真实 IM 投递另测。
- 普通 Pi 员工及历史仍走 Pi，配置和权限不变化。CX 不自动回退 Pi，不读取 Pi 原生历史。共享 Mac 的本地目录/登录不能视为跨不可信租户的操作系统隔离。

## 前一版本实验实测结果

实测用一份新 PostgreSQL 库，Backend、Hub、Engine、Runner 和 Codex App Server 均为同机本地进程，App Server 只监听 loopback，关闭个人配置与插件。Engine 实验没有可执行的 Pi 依赖，也没有设置模型 API Key。前端实验构建通过。

| 场景 | 实测结论 |
| --- | --- |
| 工作区／平台 Codex 模型 | 早期实验曾支持两类配置并触发真实回复；平台本机登录现已移除。该次实验不存模型 Key，Codex 驱动核验 ChatGPT 账号类型，没有走 HTTP 模型代理 |
| Web 主对话、续聊 | 完成真实首轮、A/B 两个 Session，以及同一 Session 记住标记；Engine 进程 PID 更换后继续读取同一 Codex thread |
| Runner MCP 和文件边界 | 两个项目同名文件返回各自唯一内容，KIKO 记录真实 read 工具回执。首次未设专用 Codex MCP 审批方式时，工具可见但不能执行；在限定的本机 KIKO 网关目录配置批准后通过 |
| 直接后台任务、主聊委派和回报 | 实际任务 Session 产生答案。另用获明确委派范围的模拟员工，主聊调用 task_delegation_create_session，创建真实任务，任务按原文回复，原主对话观察到结果；明确要求“只允许读”的初始员工正常拒绝启动 |
| 调度 | Event Hub 的分钟级 schedule 实际产生 trigger 输入，任务 Session 用 Codex 返回结果，测试后停用此 schedule |
| 活动轮 steer / stop | steer 补充的 KIKO 状态为 processed / committed，原同一个 Turn 按补充请求输出新标记；在真实 MCP 活动事件后发 stop，KIKO 终态 canceled，App Server rollout 记录 turn_aborted |
| 冷启动 stop | 实验首次复跑时 stop 落在 Runner 开窗阶段，记录 configuration_unusable，不能据此承诺启动/断线窗口与 Pi 等价 |
| 其它 | 未完成飞书、企微、钉钉真实渠道、历史 Pi Session 迁移、人工确认发起、跨员工事项写入/复核、终态同批副作用屏障、专用 Skill 目录、Bash 后台平台工具、压缩/缓存对照、积分计费。不能把这些算通过，也不据此断言 Codex 永远不支持 |

本地模型连通性测试从已登录 App Server 的模型目录读取可选推理强度和默认值，测试回执保存目录。工作区模型可从已验证目录设置默认档位，未设置则跟随 Codex 默认值。员工创建后可单独选择已验证的强度；未选或重测后原档位不再可用时使用该模型默认，从下一轮生效，原会话保留。Pi 与 Responses API 仍用原有内部档位，不显示可调入口。
