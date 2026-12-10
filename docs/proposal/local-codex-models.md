# 本地 Codex 模型：配置验收与 Engine / MCP 接入方案

**状态：** 开发分支已接入 Codex Engine；本地登录仅开放工作区模型。下文区分早期实验记录、当前规则与待验收项。

## 一期：模型配置和连接测试

- 仅有权管理工作区模型的人可在工作区选择「本地 Codex」。多工作区可分别建独立配置，指向同一部署的已登录 App Server；不共享 KIKO 会话、MCP 授权或测试回执。工作区「新建模型」在开发者模式开启时单独探测本机 Codex，不依赖首次初始化。已登录且有可用目录时显示「模型 API Key／本地 Codex」两个 Tab，本地模型从目录选择；未发现时只保留 API 表单。不让浏览器提交 App Server 地址、连接口令、OpenAI API Key 或 ChatGPT 凭证。探测目标来自部署端的固定连接配置，不跟随表单输入改变。同机指 KIKO 所在的本地部署和它信任的宿主机，不是任意工作区用户的设备。
- 连通性测试验证 App Server 协议、账号当前可选目录和所填的准确模型 ID，而不只是端口可连接。优先以无工具、无业务数据的一次性最小推理轮次验证；验收记录应明确是否真正完成模型轮次。使用原有有权限的测试和保存链路，保存须有与操作者、模型及配置版本匹配的通过回执；探测失败不能让旧回执通过。探测不调用业务 MCP，不替员工建会话，也不按业务模型扣工作区积分。「新建模型」的本地 Codex Tab 是独立入口：保存时按当前登录账号的目录重新验证所选模型和推理强度，激活可信连接，但不发起推理请求，也不绑定任何员工。已有本地配置的手动重测、API 模型验证和首次启动的助手确认不改变。
- 平台模型只允许 API 协议，Responses 可选 Codex，沿用 API 用量与积分费率。工作区本地登录走同一宿主账号的订阅额度、不经过积分代理。计费口径见[官方模型与积分](../product/official-models-and-credits.md)。
- 「连接通过、可保存」与「员工运行可用」分开。只有 Codex 驱动和权限链都接通才开放实际运行；一期不得把本地 Codex 模型 ID 转发给 Pi 或把它当成普通 API 协议，也不应自动切回另一模型。

## 已实测的边界

| 项目 | 结果 |
| --- | --- |
| 容器 → 本机 Codex | macOS Docker Desktop 上，用 KIKO Engine 镜像起临时客户端，经 `host.docker.internal` 连接只绑定 Mac 回环地址、需要认证的原生 Codex App Server WebSocket；无认证连接返回 HTTP 401。未单独启动 Codex 容器。这里验证的是 Engine 镜像内客户端的网络和 RPC，而不是现有 Go Engine 已接此协议。 |
| Unix socket | 这台 Mac 上，原生宿主机 socket 不能直接通过 Docker Desktop 文件挂载给容器使用。不能据此推断 Linux 同机部署也不支持 Unix socket。 |
| 同进程按会话供给 MCP | 同一 App Server 同时创建 A、B 两个会话。清理继承的进程级工具配置并明确下发每个 thread 的配置后，目录按 A → B → A 查询只返回各自一个模拟平台工具。A 调 B、B 调 A，以及两边调模拟个人工具的显式 RPC 均被拒，模拟服务未收到这些调用。原样启动会继承额外工具，不能只在共同配置上追加平台工具。 |
| 模型真实调用 | `gpt-6-astra` 真实跑完一轮，产生已完成的 MCP 调用事件，返回模拟平台工具结果；模拟服务只收到这一次允许的调用。Codex CLI `0.156.1` 的当前 ChatGPT 账号路径上，`gpt-6.2-sol` 不在 `model/list` 且实际返回 `model_not_found`；这不是说其他版本或账号不支持。 |
| 未覆盖 | 未证明 Shell、网络、文件系统、跨租户或原生会话的操作系统安全隔离；未验证真实 KIKO 业务 MCP、Go Engine 运行时、生产部署和撤权时的在途副作用。 |

结论：为了**同机传输和会话级 MCP 目录隔离**，不要求独立 Codex 容器。若需对不互信用户提供任意 Shell / 文件执行或共享机器，则要另有进程权限和部署隔离设计，不能以本次实测代替。

### 本分支一期验收（macOS）

收口为工作区专用前，曾用 Codex CLI 0.174.0 验证手填 `gpt-6.2-sol`：Chrome 访问隔离的本机 KIKO Backend 和 PostgreSQL，平台与工作区表单分别通过真实文字探测并保存；平台输入、输出、缓存读写积分单价按表单保存；无效模型 ID 不能保存。现有 KIKO Engine 镜像内的独立测试容器也使用同一 Go 探测实现，经 `host.docker.internal` 完成该模型的实际探测。整个新版 Compose 镜像没有作为单一端到端链路验收，且未接入正式 Go Engine 运行。

## 二期：Engine 运行链

现有 Worker 直接持有 `pi.Client`，Backend 配置也直接转换为 `pi.Model`。应抽取支持 KIKO 所需操作的驱动接口，不把 Pi 方法和历史格式强加给 Codex。参考 [Engine 会话运行时](../../agent-engine/docs/session-runtime.md)、[平台执行与隔离](../architecture/runtime-and-isolation.md)和 [Runner](../../sandbox-runner/README.md)。

```text
KIKO Backend：身份、模型与技能授权、MCP 网关和审计
       ↓ Engine 领取 Session / Turn 及授权快照
Go Engine ── 私有 App Server RPC ── Codex（会话、模型、工具调度）
       ↑                               │
       └── 轮次事件 / 文件交付           └── 仅连接 KIKO 授权的 MCP → Runner / 业务服务
```

1. **驱动和传输。** 本地 Docker Desktop 验收可沿用受认证的回环 WebSocket；不得把无认证 RPC 或调试端口暴露到公网。在同一 Linux 容器时可用 `os/exec` 启动固定版本 App Server、以 stdio 交换 JSON-RPC；同一 Linux 主机另起原生进程时，再验证私有 Unix socket 及 UID/目录权限。传输不进模型表单。App Server 支持多个 thread；RPC 凭据不是 thread 级权限，只有可信 Engine 可连接，用户和模型均拿不到。共享生产节点不能把一个人的 native 登录当作全平台运行时。
2. **创建和恢复。** 新 KIKO Session 固定驱动、模型、执行宿主和授权主体；握手后执行 `thread/start`，持久化受保护的 Codex thread ID 与 KIKO Session / 宿主绑定，再开启轮次。恢复用 `thread/resume`，验证归属和会话代次，先应用当前策略再允许新轮。不能证明原 thread 安全恢复时，明确中止并报告，不创建空线程冒充原会话，也不在原会话中自动改用 Pi。原生历史只留在受控运行目录，Pi 与 Codex 的历史不互转；KIKO 继续持有自己的业务会话、任务、交付状态。
3. **轮次和停止。** 只在 Engine 有有效分配且当前权限已生效之后调用 `turn/start`。文本增量、工具项目和终态映射到现有事件；RPC 回执是受理，不等于完成，只有收到并持久化 `turn/completed` 的终态才给用户报成功或中断。补充用 `turn/steer` 指向活动轮次；停止先收紧工具入口，发送 `turn/interrupt` 并等待终态，同时收尾 Runner 属于这一轮的执行窗口。外部副作用是否停止要单独核对，不能由 RPC 回执推断。
4. **幂等和接管。** 为平台 Turn 保留原生 turn ID、代次与事件处理游标，避免重复归档和重复投递。若启动请求已送达但结果未知，先查原生运行状态；不能确认 prior turn 未执行时，不盲目重发。业务写工具继续使用平台的事务、幂等键和审计；Engine 失联后拒绝旧代次，不凭新的心跳复活旧授权。

## 二期：平台 MCP 白名单、Runner 和 Skill

- **白名单来源：** Backend 依据企业/工作区、发起人、数字员工、渠道/群、会话场景及当前能力包，给本轮计算可用的 MCP 工具。建线程时显式下发受控配置；恢复及开下一轮前重算。若原生版本不能可靠替换正在缓存的目录，重建连接或在经验证的恢复流程中重载，再用 thread 级目录确认。刷新失败或过期就拒绝开轮，不让模型用旧工具权限继续。仓库中的 Pi 扩展不是通用授权接口，不能直接移植过去当作安全边界。
- **限制启动配置：** 使用部署端管理的进程环境、工作目录和配置；初始化时只注入白名单，关闭继承的个人 MCP、插件和不受控的客户端工具。避免载入未知项目级配置。即使旧工具名称出现在模型对话历史里，它也不能得到调用权；热刷新或工具从 UI 消失不能代替服务端撤权。
- **网关逐次验权：** 模型工具只连接 KIKO 内部受控入口，不把第三方账号凭据、数据库凭据或 RPC 口令交给模型。工具目录和调用都绑定工作区、Session、Turn、权限版本/代次和到期时间；网关再次核对具名工具/资源范围，并拒绝超范围、撤权或旧代次请求。审计记发起身份、会话、轮次、工具、结果，不记凭据。已进入外部系统的请求需按副作用事实核对。
- **继续用 Runner 管文件与执行。** 首版不给 Codex 一条绕开 Runner 的原生 Shell 或通用 HTTP 出口；原生工具、文件和网络的限制需实测，不靠提示词承诺。Skill 可以沿用 `SKILL.md`：KIKO 给模型授权清单，通过受控 MCP 读取相应正文及参考资料，脚本仍由 Runner 执行。若后续改用原生 Skill 发现，只给 Codex 看获准的只读快照，不让 Skill 声明自行扩权。当前裸 Runner 工作目录并非多租户的操作系统安全沙箱。
- **凭据和订阅归属：** App Server RPC 凭据、平台的短时 MCP 调用凭据和 Codex 自身的厂商登录分别管理。同一可信本地部署中的多个工作区可复用同一受控 App Server，但不提供租户级硬隔离，也不将个人订阅当作企业共享的官方模型。背景运行需遵守账号权限及适用条款。共享部署使用适合企业的 API 凭据与产品配置。不复制个人登录数据到部署侧数据库或镜像，不把它们写进日志。

本地运行、轮中完整回复和降级范围见 [Mac 上的 Codex 执行链](../../agent-engine/docs/local-codex-engine-lab.md)。当前由 KIKO 原有 Runner 和业务 MCP 执行；位于 Pi 扩展内部、尚未对齐业务停稳边界的能力暂不开放。

## 验收顺序

1. **一期配置：** 用独立的本地 Docker 项目与数据卷运行。在两个工作区分别创建同一宿主登录的本地 Codex 配置；核对回执、对话和工具权限不跨区。手填模型 ID，检查无 URL/Key 字段、失败回执不能用于保存。平台界面不提供本地选项，直接提交平台测试或保存请求也拒绝；平台 API 模型计费不变。验证通过后可保存且不改变现有 Pi 执行，清理临时进程、凭据和 Docker。
2. **二期最小执行：** 先用一个测试员工的 Web 手动后台任务验证创建、完成、补充、停止、断线重连、重启续接和文件交付，不开放写业务工具。两线程重复 A/B/A 用例，同时验证授权目录、实际调用、跨会话拒绝、撤权/过期后的旧连接及未知结果不重放。
3. **上线前：** 单测和实际部署验证内建 Shell、文件及网络不能绕过 Runner/网关；按群、账号、确认和跨员工场景验证权限；验收计费来源和去重后再开放相应员工。生产部署不默认复用 Mac Docker 的开发网络配置。

外部参考：[OpenAI Codex App Server](https://learn.chatgpt.com/docs/app-server) · [Codex MCP 配置](https://learn.chatgpt.com/docs/extend/mcp) · [Sign in with ChatGPT 条款](https://openai.com/policies/sign-in-with-chatgpt-terms/)。


## 员工创建时选择执行引擎

平台和工作区 API 模型配置只保存接口协议与访问配置。同一条 Responses API 配置可由 Pi 和 Codex 员工复用。创建员工时，选普通 API 模型默认 Pi，Responses 可切到 Codex，Chat Completions 和 Anthropic Messages 仅支持 Pi；选本地登录 Codex 时执行引擎固定为 Codex，模型管理只读显示。改选模型在创建表单中恢复对应默认；一旦创建，后端锁定员工引擎，只能更换同引擎兼容的 API 模型，本地登录员工固定创建时的模型。默认助手仍以 Pi 运行。从 main 升级时迁移 150 为既有员工设置 Pi；迁移 152 删除预览版模型引擎字段，不改员工引擎或已有会话。部署端需要先停稳读取旧模型字段的预览版进程，再执行迁移；不要在已经删除字段的库上启动旧预览版。

旧实验配置不兼容、不迁移。Codex 首版允许异步压缩和工具搜索降级，Pi 保持原行为；权限校验与结果隔离不在降级范围。

推理强度：本地 Codex 连通性测试从 `model/list` 记录所选模型的可用档位与默认值，随可信回执保存，表单不自行提供目录。测试通过后可从目录中设置工作区模型默认档位，不选则跟随 Codex 返回的默认值。员工创建后独立选择，可恢复工作区模型默认；从下一轮开始传 `turn/start.effort`，不更换模型或原生 thread。重测发现旧档位不可用时使用更新后的默认档位。Pi 仍使用现有固定策略，不增加设置入口。

## 会话工作目录对齐

**状态：** 已实施，以[会话目录规范](../spec/harness-work-directories.md)为准。API Codex 使用 Engine 会话临时根下的 `<session_id>/work`；本机 Codex 使用宿主机数据根下的 `workspaces/<workspace_id>/sessions/<session_id>/cx/work`。Engine 通过挂载的 `workspaces/` 建目录，App Server 使用宿主机绝对路径（macOS 和 Linux 一致）。普通 Compose 不依赖宿主机 Codex 挂载。原生 thread、Runner 项目和持久历史不自动迁移。

验收：两种 CX 新会话使用独立工作目录、普通 Compose 保持不依赖宿主机挂载。此次不加旧目录兼容和迁移，也不承诺宿主机强隔离。

## 会话目录收口（已确认）

按[会话目录规范](../spec/harness-work-directories.md)共用相对目录布局。内置 Pi 与 API CX 共享 Engine 持久根，本机 CX 使用独立的宿主机数据根。保留 Pi 路径及 Runner、Skill 行为。内置和本机 App Server 各自管理自己根下的 `codex/`，标准启动复用宿主机 Codex 已有的文件型登录，不复制凭据。Engine 不搬单个原生历史文件，也不重置旧 thread。
