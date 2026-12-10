# Codex Engine：标准镜像与本机验证

Pi 仍是默认执行引擎。同一个 Engine 可以同时运行 Pi 和 Codex 员工，不再有全局实验开关。API 模型配置不绑定引擎；创建员工时普通 API 模型默认 Pi，Responses 可选 Codex，本地登录 Codex 强制 Codex。员工创建后锁定引擎。API 模型只能换同引擎的 API 模型。本机登录 Codex 员工不能换任何模型，模型设置也不能改既有本机登录配置的 Model ID；需要其他模型时新建配置和员工。已有会话继续使用原快照，不迁移原生历史，不自动回退。

| 执行引擎 | 可选协议或连接方式 | 状态 |
| --- | --- | --- |
| Pi | Chat Completions、Responses、Anthropic Messages | 默认 |
| Codex | Responses API、本地 Codex 登录（无需模型 API Key） | API 模式由标准镜像启动内部 App Server；本机登录使用独立的宿主 App Server |
| Claude Code | Anthropic Messages | 预留，不开放 |

兼容矩阵由 Backend 的 `harness_config.go` 维护。Event Hub 启动迁移 149–152：从 main 升级时已有员工默认 Pi，模型不再保存引擎字段。迁移只执行一次，重启不覆盖。系统默认助手仍使用 Pi，本地 Codex 不参与默认模型选择。工作区 Responses 使用已授权 API 凭据，平台 Responses 经现有平台模型代理计费。本机登录仅能由工作区单独配置，不走积分代理；可以由多个工作区共用一个已登录的宿主 App Server，各自保留模型记录、原生 thread、Runner 项目及 MCP 授权。旧实验数据不作兼容，用新测试库。Codex 首版允许异步压缩与工具搜索降级，Pi 不变，不能降低工具授权。Responses 配置页的测试验证模型 API，不能替代 Codex 完整业务端到端测试。

## 本机复现

在 Mac 上构建 Backend、Event Hub、Engine、Runner、Web 和 Runner builtin MCP，再用 `agent-engine/tools/start-local-codex-lab.sh` 启动。脚本绑定回环端口及独立 PostgreSQL，不重用 Pi 环境数据库；用受保护的临时 Codex home 和本机已有登录，退出时清除临时认证文件。不能把这个临时栈用于发布，也不能把 Mac 登录文件挂进容器。

- `local-codex-engine-lab.cjs`：模型绑定、会话和工作区隔离、Runner 文件、Engine 重启、任务会话、停止。
- `local-codex-workspace-e2e.cjs`：Chrome 工作区模型配置和真实主聊、任务卡、后台回告、附件和 Bash 完成回执。与上一个脚本使用相同的 `KIKO_LAB_DIR`、`KIKO_LAB_BASE`、`KIKO_PLAYWRIGHT`；可用 `KIKO_LAB_EXTENDED=1` 运行上传、续办和触发器扩展用例。用 `KIKO_LAB_CASE=bash-steer` 验证在 Bash 回告进行中发送附件，当前轮须成功读取文件，不可等到另起一轮才成功。用 `KIKO_LAB_CASE=employee-engine-choice` 验证创建员工的选择、锁定及重启后的绑定；`KIKO_LAB_API_PROVIDER` 指向支持 Chat Completions 与 Responses 探测的回环测试服务。
- Codex 主聊与 Pi 使用相同的静态 Runner 目录和获准的 Manager 业务工具；只有真的调用 Runner 工具才等沙箱并打开当前轮的窗口。Bash 完成照常走系统回执，不因需要唤醒原任务而提前依赖 Runner 就绪。只有 Engine 核验了触发来源，才通过 App Server 写入只适用于紧接输入的固定来源说明；回执正文及批次内其他内容只作为普通输入传一次。恢复原 thread 时仍按当前输入装配，用户写出的同名标签不能改变来源或权限。

针对 Responses，可用独立、无登录的 Codex App Server（配置 `KIKO_RESPONSES_CODEX_WS_URL/TOKEN`）运行 `go test ./internal/codexlab -run TestAppServerResponsesProvider -v`，它只请求本机模拟服务器，不调用真实提供商。MCP 仍限定当前已授权的本机目录；旧事项的跨员工经办/验收仍不开放。测试脚本此处只用于本地验证，不可用来部署。

## 镜像中的 API Codex

- **安装与启动**：标准 Engine 镜像默认安装固定的 Codex CLI 0.175.0，容器入口独立启动 API App Server。App Server 使用镜像生成的私有 `config.toml`，不加载宿主机登录、设置或插件，不等待它就绪才启动 Engine。旧的私有 API 目录若已经放入自定义 `config.toml` 或登录文件，先保留并移出原文件再启用托管模式。Engine 的就绪探针仍只代表可接收分配；App Server 无法启动或退出时，Pi 仍可启动、处理任务，API CX 请求失败，不向 Pi 或本地订阅回退。
- **连接与凭据**：自带 App Server 仅监听容器回环 `127.0.0.1:4187`；启动时生成仅内部使用的随机能力令牌，存放在 0600 临时文件，Engine 只接收路径 `KIKO_RESPONSES_CODEX_WS_TOKEN_FILE`，应用退出清理文件。受管子进程不继承这些连接变量；现有同 UID 的裸 Runner 仍不是系统级安全沙箱，不能将此理解为对任意不可信 shell 的隔离。工具桥默认仅监听容器回环 `127.0.0.1:4188`。两者都不向外发布。模型 API 凭据继续由现有工作区或平台模型配置按调用提供，不是这个连接令牌。
- **已有连接／禁用**：部署端显式设置 `KIKO_RESPONSES_CODEX_WS_URL` 时，镜像不另启动 API App Server，Engine 使用该回环连接及其 `KIKO_RESPONSES_CODEX_WS_TOKEN` 或 `KIKO_RESPONSES_CODEX_WS_TOKEN_FILE`（只能提供其一）。`KIKO_CODEX_API_AUTOSTART=0` 可关闭镜像自带实例，不影响 Pi 与本地 Codex。
- **会话工作目录**：API CX 使用 Engine 会话临时根的 `<session_id>/work`，这不是 Runner 项目 CWD，也不改变 Pi 的原生历史。
- **历史**：托管 API App Server 的 `CODEX_HOME` 是 `$KIKO_STORAGE_LOCAL_ROOT/codex`（Compose 默认 `/mnt/kikoteam/codex`）；随已有 KIKO 磁盘一起持久化、备份。每个执行 Session 在与 Pi 和 Runner 同级的 `cx/session.json` 记录原生 thread ID，App Server 仍自行组织 JSONL，不由 Engine 移动 rollout。已有独立卷不自动迁移或删除；本次目录规范只用于新部署/测试环境。外接 API App Server 自行负责其状态。

## 本地 Docker 拓扑

普通 `compose.yaml` 已自带 API Codex。macOS 和 Linux 原生 Docker 上标准 `./start.sh` 为托管本地 CX 准备隔离的连接、会话和工具桥配置，**不会启动宿主机 Codex，也不要求提前安装 CLI 或登录**。已有实例在下次正常启动加载新挂载；不为启用本地 CX 停掉正在运行的实例。

1. 在 KIKO 模型页选本地 Codex，填入 Model ID 后点「测试连接」。启动器只在收到首次测试或已验证员工的实际请求时按需启动 App Server。只配置不测试不会启动。仅在宿主机 Codex 确认未登录时，在原终端运行 `codex login` 再测试。托管启动复用该终端 Codex 的文件登录，只在 KIKO 私有目录建立指向原 `auth.json` 的链接，不复制凭据，不挂入容器。需要 Codex CLI 0.174 或更高。当前系统密钥环登录不能共享时，返回单独的说明，不要求再登录。
2. 只有宿主 App Server 就绪才发布可信连接；Backend 验证账号与模型后，Engine 从下一轮使用。已验证员工的请求可以拉起已退出的 App Server，但若连接变更仍要重新测试。无需编辑项目根 `.env`，也不重启 KIKO。仅排障时用 `./start.sh codex`。

**Local macOS and Linux quick start.** The standard `./start.sh` prepares the private mounts without running or requiring the host Codex CLI. Test a local Codex model by ID or use a previously verified employee to start the App Server on demand. The agent reuses a saved, file-backed host Codex login. Run `codex login` in the same host terminal only when the native CLI reports it is signed out. The plain `./start.sh codex` command is for troubleshooting. No project `.env` edit or KIKO restart is needed once the initial mounts are in place. Previously running installations get the mounts on their next normal start. macOS uses Docker Desktop host routing. Native Linux Docker uses a private bridge for host ingress. With Codex CLI 0.174 or newer, KIKO links to the same owner-only file so Codex retains a single refresh/lock target. It does not copy native config, skills, history or OAuth credentials into the KIKO tree or containers. An OS keyring-only login is reported as unsupported for reuse, not as signed out. Remote Docker, Docker Desktop on Linux and rootless Docker without a host-owned bridge are not covered by automatic setup.

- **私有目录**：按真实 checkout 路径生成独立的 `~/.kiko-codex/checkouts/<checkout-key>/`，不能和 KIKO Runner 数据根重叠。原始令牌文件在准备目录时一次生成（0600），不挂进容器；宿主服务就绪后才向连接目录发布凭据记录。连接目录由 Backend 写入验证结果，在 Engine 容器内只读；Runner 不接收连接配置，但默认是同容器、同 UID 的子进程，只读挂载不是对它的文件隔离。本地 CX 的 `codex/` 历史和宿主账号凭据不挂入容器。
- **会话目录**：macOS 与 Linux 容器拓扑均由 Engine 通过同一个挂载创建本地 CX 会话目录，并向宿主 App Server 传递宿主机绝对路径。仓库换位置会选用新的 checkout 数据根，不自动搬迁原生历史。本机 CX 当前目录是宿主机上的 `<本地 CX 数据根>/workspaces/<workspace_id>/sessions/<session_id>/cx/work`；`compose.codex.yaml` 额外挂载本地 CX 根下的 `workspaces/`，不挂它的 `codex/`。自管 Mac App Server 仍可使用单独的本机数据根，并创建权限为 0700 的 `workspaces/`；KIKO 不从容器中改写正在运行的 Mac App Server 设置。
- **MCP**：overlay 仅将工具桥发布至宿主机 loopback（默认 4188），供宿主机 App Server 调用。桥只接收 Engine 已登记的轮次地址，固定目标和原有授权，不开放通用转发；轮次结束注销地址。macOS 通过 Docker Desktop 的 `host.docker.internal` 访问回环 App Server；Linux 仅让 Backend 和 Engine 把专用的 `kiko-local-codex.invalid` 映射到该 checkout 的私有 Docker 网桥地址，App Server 不监听公网地址。Linux 启动需要 `iproute2` 与 `lsof`；远程 Docker、Linux 上的 Docker Desktop、无宿主机网桥的 rootless Docker 不走自动装配。
- **历史**：已有会话使用原模型快照和对应 App Server。API 员工换模型后新会话使用新配置；不移动已有 thread，不在失败时切换线路。

### 本机连接恢复与手动拓扑

- **托管恢复**：「测试连接」成功才将连接保存为专用目录的 `.env`（0600）。宿主服务退出时撤掉 `app-server.env`；仅重新就绪且地址与令牌仍匹配才可复用，不回退到 Pi。首次正常启动后安装的宿主监听器只响应一份空的请求标记，不执行容器提供的数据。通过 `./start.sh down` 停完主服务时，仅停止启动器自己管理的 App Server。默认宿主端口 4186；需要排查端口冲突时可查看数据根 `last-auto-start.log`，手动用 `KIKO_LOCAL_CODEX_APP_SERVER_PORT` 更换端口并重新测试。
- **手动模式仍支持**：macOS 自管拓扑的操作者可用 `agent-engine/tools/start-host-codex-app-server.sh login` 和 `start 4186 /绝对路径/令牌文件` 启动，并在部署中显式传入 `KIKO_LOCAL_CODEX_WS_URL/TOKEN`。改这套环境变量要重启消费者。非标准 Compose 也可依序加 `compose.codex.yaml` 与 `compose.codex-managed.yaml`，并沿用 `publish-local-codex-connection.sh` 提交可信候选连接。
- **范围**：这套宿主机配置仅供本地开发，不公开部署，也不构成对不可信租户的系统级隔离。地址和令牌均不由浏览器传入，也不回传。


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
- 任务卡人工确认、换单、整改重审和交接复用 Manager 的卡流程，CX 从当前 Input 获得的平台 MCP 不暴露停稳或执行授权操作。整改只有确认候选和重新发起审批；Pi 原生确认弹窗和旧事项验收不移植。Pi、本地 CX、API CX 都可交接给有权限且模型配置兼容的员工，API CX 包括工作区与平台 Responses 模型。按接手人配置和业务权限受理，不在交接前探测 App Server；交接提交后如果接手方的模型、环境或必要任务卡工具不可用，原卡显示执行受阻，当前接手人和卡版本不变；用户补充后可以继续。
- 轮次 MCP 入口在确认／交接入口执行期间拦截同轮新调用；其他工具仍在途时，确认／交接不受理。受理后继续拦截 Runner、插件及无明确卡片范围的写操作。只依据 Manager 的内部回执识别原卡；显式指向另一张卡的补充、停止、提交结果、更新进度、保存产物由 Manager 逐卡鉴权。原卡原有的查询和确认期间允许的操作不变；还在执行、回执未知或没有可验证的原卡时都不扩大写入范围。Manager 对各卡、身份、版本和状态仍是权威。Engine 根据内部 MCP 元数据核对持久回执、等待原轮和 Runner 停稳，未知结果不自动重放。App Server 可能串行派发同一模型响应里的调用，网关不伪造原生批次证据，不能宣称和 Pi 的整个同批拦截逐项等价。
- App Server WebSocket 在执行中断开时，不重放原轮。重新使用同一个 native thread 前，只读检查旧轮已空闲，并在新连接第一次 resume 时重新绑定当前轮目录；工具未就绪不调用新模型轮。明确被原轮拒收的 CX 插话回到平台队列，等待下一轮；传输断开、超时或结果未知不能据此重发。已实测中断 WebSocket；不等于宿主机崩溃接管，也未覆盖恢复等候期间再次停止。
- [已授权 Skill 和第三方 MCP](codex-resources.md) 复用 KIKO 的发布版本和 Backend 账号代理，按调用重验。不能加载本机个人插件、向模型发送上游密钥或绕开 Runner。Pi 异步压缩不移植，普通主聊工具不依赖专用搜索。付费媒体和真实 IM 投递另测。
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
