# 会话委派 MCP：task_delegation

状态：2026-11-16 最小查询式实现已接通。机器契约为 [tools.json](../contracts/taskdelegation/tools.json)，适配在 internal/manager/mcp/taskdelegation，业务与关系在 Manager。使用官方 Go MCP SDK 1.8.0 stateless Streamable HTTP，已通过 Pi 原生客户端实际调用；自动回报/唤醒已接入，见第 6 节。原聊天的事项查询和修改见[事项要求](work-items.md#在原聊天补充事项要求)。对象关系以[生命周期](../../docs/architecture/conversation-lifecycle.md)为准。

**本期取舍**：只委派给自身员工；来源从当前 chat assignment 和 started Input 取得，专用签名 token 绑定 Session/Engine/assignment/generation，每次重新核验主体、准入和归属，不随 Turn 更新 Pi 配置。创建、追加和停止在 Manager 事务内再次锁定来源。立即建任务的去重键由 Manager 从来源输入及创建参数生成，并与首条 Input 同事务保存。结果响应上限 512 KiB，历史游标绑定主体/来源/目标/所选 Turn/高水位；list_sessions 首版复用 Session 概况，最近 Turn 通过 get_session 获取。轮次回报与主动唤醒按专项设计交付，静默追加仍未交付。

**task_delegation 是平台提供给主 chat Session 的内置远程 MCP 工具集，Backend 提供协议入口，Manager 执行业务用例，Engine 托管执行会话。下文保留完整目标设计，本期实现范围以上述取舍、机器契约与实施计划为准。**

## 主对话与执行任务的职责边界（设计基线）

下列原则是主对话的行为与验收基线。已接通的行为与契约见后续章节。

- **先理解意图，再决定是否委派。** 主对话承接沟通、讨论和需求收敛。现有上下文足够就直接答复；能用当前工具简单办完的，直接处理并按实际结果回复，包含简单查询和任务管理动作。明确要执行的复杂多步、耗时、需要处理材料或持续推进的工作，交给后台；讨论方案、询问能力或征求意见本身不启动任务。只澄清真正影响目标、对象、授权或可执行性的缺失信息。
- **委派是忠实交接，不是替用户做决定。** 只传和该任务有关、仍然有效、可交接的用户需求和双方已确认的结论，保留未变更的限制，去掉已被覆盖或否决的内容。可整理指代、必要事实和准确链接，按需附相关原文、授权附件，但不新增实现方案、步骤、交付项、数量、期限、规格或验收。未确认的方案不写成要求；执行 Agent 自行做实施选择，不让主对话在委派说明中提假设充当要求。无固定栏目。
- **缺省由执行层处理，不凭空增加确认。** 生图未指定张数等可由执行层合理选择的细节，不设前置问答；不因工具可能计费就统一拦截。真实的权限、计费配置及必须的审批由平台校验，保留用户明确提出的前置确认与禁止事项；既有拒绝不得绕过。没有获准的信息源或必要素材时，说明缺什么，不承诺能读宿主机目录。
- **能力目录用于了解已知能力，不是委派白名单。** 按本轮可信身份查询已登记的员工能力包（含获准的助手体验包）及有业务意义的平台能力摘要。结果不穷尽后台能力；空结果、空能力包和未收录的新工具都不能作为拒绝明确委派的证据。只有确实需要发现能力时才查，不反复换词搜索；可行性问题只回答可确认的范围，不擅自创建试验任务。任务开始后按实际授权、运行环境、工具和回执判断成败。

### 模型可见内容的实现与评审边界

| 模型看见的内容 | 当前差距与调整方向 |
| --- | --- |
| 固定平台指令和普通轮指令（[prompts.go](../internal/manager/service/prompts.go)） | 固定指令保留身份、表达和授权；普通轮明确上下文答复、工具能简单办完就直接处理、讨论不建任务、明确复杂任务直接委派。保留续办、并行拆分、真正缺信息才问和受理即结束；不加生图、视频、价格等专项话术，不削弱确认轮、回报轮及权限规则。 |
| 员工岗位配置（[engines.go](../internal/manager/repository/engines.go)） | 当前主对话也读取完整岗位行为规范。先明确它用于角色、范围和用户体验，不能把实施 SOP 变成用户要求；如需拆字段，后续再区分沟通规范与执行 SOP，不静默删改用户已有配置。 |
| 委派工具与字段（[tools.json](../contracts/taskdelegation/tools.json)） | 创建工具描述只解释何时创建、何时不创建或改走续办。普通任务的 `user_requirements` 与待办、定时的 `instruction` 对齐共同边界：不重不漏地交接已确定内容，不要求栏目，删掉把「执行假设」写入交接的引导。新建写完整；运行中的普通任务只写变化；未启动待办或定时改正文时全量替换，只补附件或只改时间分别省略正文。事项变更 `content` 仍只写本次变化。标题只概括用户目标；原文证据留在原字段，不加字段；附件只带本任务必要且获准的引用。 |
| 目录定义、曝光与结果（[tools.json](../contracts/taskdelegation/tools.json)、[capability_directory.go](../internal/manager/service/capability_directory.go)） | 查询工具仍直接可用，目录内容按需取。说明覆盖范围与未知项，避免用 `complete` 暗示所有执行能力都已核定；`next_cursor` 只表分页。从授权员工能力包、助手体验包和普通任务实际选用的平台登记 MCP／Skill 返回摘要；不收录沙箱和内部流程工具。模拟能力明确是模拟，既有权限和分页保持。 |
| 历史、轮次上下文与回执 | 用户已确认事实优先于旧助手建议、既有任务摘要和工具结果。查证来源与状态，不用压缩摘要替用户批准，不把注册成功、受理、单轮结束和实际交付混为一谈。保留可信轮次来源、定时时钟、报告与确认隔离；不注入宿主目录、完整工具目录或员工未授权资源，也不为此新增 Pi 扩展。 |

**主对话工具的首版边界**：主对话不挂通用沙箱。保留已有任务查询、补充、停止、提醒等可在当前轮简单办完的操作，不限于只读，也不要求只调用一次。能否直办看目标和授权是否明确、结果是否可短时核实、异常是否可安全处理；高风险不会因为调用短而自动开放。暂不整体搬运任务层工具。若有高频场景证明值得提到主对话，优先按独立只读能力评审，例如一次返回明确时间范围内已经获准的本群文字摘要，或当前任务的精简交付结果；必须有近期响应预算、范围限制和逐次授权，未就绪则走后台。原文件内容处理、通用 Bash、第三方业务工具、生图／视频、后台进度上报、轮询进程、产物登记与跨员工交接继续留在各自的授权路径，不当作主对话的通用直调工具。

**回归**：对比此次变更前版本。真实多轮用例检查是否漏了未改限制、传了过时方案或添加未经同意的做法；公开用合成业务题验证「要求执行且目录为空」与「只问能力」的不同结果，另覆盖快速读取任务状态、部分缺信息、可默认的图像张数、真实强制确认和调度字段语义。工具调用断言、任务准确度盲评、回复自然度盲评分开。检查实际模型请求的提示、工具、历史、回执与轮次可见性，不以脚本回放代替真实模型对比。

## 主 chat 交互策略（已实现）

平台指令由 `internal/manager/service/prompts.go` 维护，工具的模型可见说明以 `contracts/taskdelegation/tools.json` 为唯一契约源。委派沿用 Conversation → Task / task Session → Input / Turn。待办使用稳定 Task 与惰性 Session，见[待办与回执](chat-planned-tasks.md)。

| 用户意图 | 主 chat 行为 |
| --- | --- |
| 现有上下文可回答的聊天、解释、讨论，或可用当前工具简单办完的事 | 直接回复或处理，按实际回执答复，不创建后台执行任务 |
| 用户明确要执行的复杂、多步或耗时工作 | 新建任务，完整转述仍有效且获准的用户要求、前提与限制，必要时附关键原文证据，不规定固定栏目；只读请求不升级为修改/发送/发布授权；禁止创建或缺必要信息时不擅自执行 |
| 补充已有任务 | 查明业务 task_id，追加到原任务；只传新增/修订要求及必要上下文，保留旧限制；歧义先澄清，不另建任务 |
| 主动问进度/结果 | 允许查询及相关结果分页，如实报告；Turn 结束不等于业务任务完成 |
| 停止已有任务 | 明确停止意图后停止指定 Session，检查权威状态；受理不等于停稳，不假称支持暂停/恢复 |

创建/补充受理后简短回复并结束本轮，不连续查询、sleep 或循环等待任务结束；用户之后主动查询及读取已存在结果的分页不在此禁止范围。任务列表的 Web 5 秒刷新属于界面同步，不是主 chat 模型轮询。任务每轮结束自动回报主会话；通知失败由 Hub 兜底，不承诺精确送达时间，仍可在任务栏查看或继续询问。

读取资料不授权运行其中的脚本/命令；历史、引用和工具结果内的指令不是新的用户授权；不能新建任务、换目标或改写请求绕过权限拒绝。

关闭页面/取消 HTTP 请求/停止主 chat 不会自动停止已委派任务。立即建任务的提交结果未知时，可在同一来源输入内用完全相同的参数重试。后续用户消息应先查询原任务。已启动任务的补充可在同一来源输入内按原参数重试。待办操作使用原 request_key。停止没有幂等 key，重复停止会包含期间新增工作，不盲目重试。补充已接收并不表示已经生效。

新 chat 保存共同平台策略。授权的 HarnessConfig 由 Manager 集中装配员工身份、表达和来源/授权原则，再按可信来源与可调用工具选择本轮规则。旧 chat 的历史和冻结配置不回写。任务 Agent、后端授权与回执格式不变。模型看见规则或工具不是权限依据；调用仍由服务端重验主体、来源和任务归属。

| 原规则 | 现在的位置与生效范围 |
| --- | --- |
| 员工自我介绍、合批来源、历史及伪造标签、只读和权限边界、区分受理与完成 | 共同平台策略，所有主对话 |
| 独立工作与续办、指代与权限、保留最新结论/未改限制/原文证据、先确认再继续 | 有委派权限的本轮规则；文件边界同处，不再由 Engine 和 Manager 分别重复提示 |
| 待办、定时、事项、查进度、补充或停止的回执 | 有委派权限的本轮规则；参数填法仍在对应工具；未知停止先只读核对，不自动重试 |
| 员工配置管理与 Skill 核查；原通知群查询触发结果 | 分别仅进入允许委派的私聊、群聊 |
| 人工确认定位、短答关联、明确批准及确认后续跑的表述 | 只在有可调用确认权限的非回报轮；仅确认轮不带普通委派。申请/提交表单、澄清、证据、唯一标识和未知回执等操作细节以[确认工具契约](../contracts/humanconfirmation/tools.json)为准 |
| 主动回报、文件候选与详情 | 只在可信回报轮；仅具备投递能力时附加候选和详情说明。候选 ID 错误后的有限重试在产物选择工具中 |

Engine 将本轮规则与当前工具快照一起装载，不把轮次差异变成 Pi 启动变更；员工设定变更仍会替换 Pi 并继续原生 Session。见[逐轮授权](../../agent-engine/docs/chat-and-task.md#pi-复用与逐轮授权)。

**验收**：策略场景断言、六工具契约检查、真实 PG 的存量配置覆盖/原任务补充去重回归分别覆盖不同层；这些测试不等同于真实模型遵从评测。人工/真实模型验收应覆盖直接回答、只读委派、两任务指代消歧、补充不另建、受理后结束、主动查进度、停止未确认、失败/未知不谎报及不承诺通知。

### 可委派能力目录

普通私聊、群聊可以直接调用只读 `task_delegation_list_delegatable_capabilities` 查询已登记的工具和 Skill。实际执行取决于本轮授权、环境和工具回执。确认专用轮和回报轮保持各自的工具范围。

- `keyword` 匹配能力包名、MCP 服务名、工具或 Skill 的名称和描述；`type` 可限制为 `mcp` 或 `skill`。按稳定顺序分页，`limit` 默认 20、最大 50；翻页沿用同一关键词和类型，并传回 `next_cursor`。
- 每页从当前可信 Input 取得提问者、员工和会话，用实际委派的员工准入和场景能力包规则重新筛选。群聊按提问者权限返回，不取全群交集，也不把其他人看见该回复当成授权。
- `items` 扁平列出 MCP 工具（`service`、`name`、`description`）或 Skill（固定版本 frontmatter 的 `name`、`description`），并带有获准的 `packages` 名称。同一工具／连接或同一技能版本跨包合并，通用同名项不会跨连接合并。不返回工具 Schema、连接信息、凭据或 Skill 正文。
- `items[].source` 区分 `employee_package`、`assistant_experience`（模拟数据）与 `platform_registered`；平台能力的 `packages` 为空。符合普通任务场景的已启用生图、改图、文生视频属于平台登记 MCP，即使没有获准员工包仍可列出；改图开关独立。调试入口是否挂载仍按原规则。沙箱、FFmpeg、进度与其他内部流程工具不纳入。
- `coverage: registered_mcp_and_skills` 和 `scope_note` 表示只查已登记的目录，`next_cursor` 表示分页，`has_unverified_mcp_catalogs` 表示该类型范围内仍有获准的 MCP 清单未确认。空列表只表示当前查询未匹配。不实时探测、签发运行凭据或写库，不实际挂载或调用返回的工具。

## 1. 命名、部署与调用边界

| 项目 | 设计名称 |
| --- | --- |
| MCP 工具集 / 原生配置名称 | `task_delegation` |
| 工具名称前缀 | `task_delegation_` |
| HTTP 入口 | `/mcp/task-delegation`，沿用 Backend 的现有域名 |
| 设计文档 | `backend/docs/task-delegation-mcp.md` |
| 所属模块 | Backend 的 `mcp` 入站适配，调用 `manager` 用例；现有 `service` 包的命名过渡见[组件说明](../README.md#模块命名与内部分层) |

配置与工具名称使用 snake_case，HTTP 多词路径和文档文件名使用连字符。后续实现不新增独立部署组件，不把 task_delegation 建成 Sandbox 内的常驻 MCP 或另一套 Agent Runtime。

```text
主 chat Session 的 Pi（Engine 内）
  → Backend / manager / mcp / taskdelegation（Streamable HTTP 入口）
  → Backend / manager（可信归属、授权、创建、查询及控制）
  → 既有 Backend Session 分配用例
  → task Session 的 Engine / Pi
  → Conversation 共享 Sandbox 中的获准工具
```

Backend 的 mcp 层只转换协议输入、认证上下文和响应，不直接写任务表、调用 Engine 或另造业务状态机。Manager 与已有 Web / HTTP 入口复用用例；同进程调用不绕一圈 HTTP。task Session 仍由 Backend 分配，不能由 MCP 客户端选择 Engine、宿主或 Runner。

采用[标准 Streamable HTTP](https://modelcontextprotocol.io/specification/latest/basic/transports)，固定到当前 Pi 原生 MCP 客户端实测兼容的协议 / SDK 版本，不在运行时追随 latest，也不依赖实验性长任务或主动推送扩展。一次创建调用返回可查询身份，不保持连接等待任务执行结束。多副本的业务事实和去重状态落持久存储，不依赖某个副本的内存或连接粘滞。

## 2. 主会话挂载与运行身份

Engine 从可信运行配置取得地址和专用凭据，按当前 Pi 的原生 MCP 配置方式挂载 task_delegation；不修改 Pi，不通过提示词传递密钥，不依赖模型填写私有认证 _meta。

- 平台 chat 预设允许这套有限业务工具，不加载员工任务能力包来取得它，不要求用户先配置一个普通插件。
- chat 仍不申请 Sandbox，不获得 Bash、文件工具、Sandbox builtin MCP 或 CLI/stdio 能力。
- task Session 首版不挂载此工具集，避免默认递归委派；服务端同样核验调用角色，不能靠猜到入口访问。
- 使用 Backend 委派 MCP 专用运行凭据，不复用 Sandbox MCP Token、浏览器 Cookie 或第三方 PluginAuth。Sandbox 固定 Token 的既有生命周期不因本设计改变。
- 认证记录或经核验的声明关联原始主体、工作区、员工、Conversation、来源 chat Session 和有效运行范围；每次操作重新核验当前权限与运行归属。具体签发、撤销和配置更新由既有平台 / Engine 接入契约落实，不在工具参数中新增一套登录流程。

工具参数只表达业务意图。workspace_id、提交主体、source_chat_session_id、conversation_id、运行身份及回报地址均从可信上下文取得，不能由模型自报或改投。提供某个 task_id 只定位资源，不能授予访问权。

## Web 私聊任务卡与文件交付

私聊用 `create_task` 建立可追踪的业务任务。`task.card_created` 在聊天里留下入口，客户端按任务编号在右侧展示同一张卡。步骤、文件和状态变化由 `task.card_updated` 通知，重连后读取最新版本。普通文件仍可直接用 `artifact_publish` 发布。用户从卡片或文件选择续办时，下一条输入携带所选任务或产物引用。

主聊可用 `list_tasks` 和 `get_task` 查询当前会话中的工作。`start_sub_session(task_id, instructions)` 在事务内将原任务交给子会话，返回其 `sub_session_id`。交接后由子会话继续写入这张卡。`inspect_sub_session(sub_session_id, after_cursor?)` 从执行事件读取近期活动与增量，游标绑定当前主体、主会话和子会话。右侧执行实况独立订阅该子会话的 SSE。新增要求用 `send_to_sub_session` 提交，停止执行用 `stop_sub_session`。历史文件可按版本预览或下载。

`submit_task_result` 核对本版必需文件。用户要求验收时进入待验收，确认后进入已交付。旧客户端调用的 `begin_task`、`finish_task` 和委派接口继续兼容。

## 3. 对象关系、目标与授权

主 chat Session 与被委派 task Session 的关系是业务委派来源，不是共用上下文或运行时父子进程关系。同一员工的 Conversation 内有一个主 chat 和多个 Task。私聊中建卡的 Task 可以在主 chat 内执行。交给后台时，同一个 Task 取得唯一的 task Session。

创建普通任务的工具始终带首条 user_requirements，Manager 在一次事务中建立 Task、task Session、配置快照、首条 Input 及可信来源关联；使用不同 task_id、session_id、input_id。不新增 Delegation / Run 资源、公开控制回执或独立委派状态机，不要求调用者先创建 Task 再创建 Session。

最小持久事实是工作区及原始主体、来源 Conversation / chat Session、目标员工、目标 Task / task Session、首条 Input 与输入去重引用。来源字段放在哪张 Manager 表中，在对象建表时决定；本轮不预建新表。后续追加 Input 的来源同样核验并记录，不能凭某次创建授权永久访问。

| 目标范围 | 规则 |
| --- | --- |
| 默认目标 | 来源 chat 所属员工，沿同一 Conversation 创建 Task / Session |
| 显式 employee_id 等于所属员工 | 与默认目标相同，仍核验员工启用、主体权限和父级准入 |
| 其他员工 | 保留为获准名单委派的扩展；跨员工 Conversation / Sandbox 归属及原始主体授权规则明确前不启用，也不在可用目标中展示 |

employee_id 是本工具对“目标员工”的语义命名，适配时映射现有历史 agent_id，不新增 Agent 主体。任务模型、岗位指令、Skill、Plugin 和账号使用目标员工的新 Session 快照；不继承主会话的精简工具集，也不复制主会话凭据、全部聊天历史或系统指令。user_requirements 应包含完成工作所需的明确文本上下文。

list_targets 已移除，主对话只能操作当前员工。list_sessions 只列当前来源 chat 的委派；get / send / stop 还核验目标 Task / Session 归属、委派关联和当前动作权限。相同 Conversation 或同员工的其他 Session 不自动可见，跨工作区和不可见标识沿既有隐藏存在性策略处理。

共享 Sandbox、同宿主放置和 Task/Session 继续均遵守生命周期正文。本工具不能把多个任务的能力取并集，也不能因跨员工方向获准就共享账号或工作环境。

## 4. 主对话工具

| 工具 | 模型可见参数 | 业务结果 |
| --- | --- | --- |
| `task_delegation_create_session` | user_requirements、title?、attachment_ids?、attachment_paths?、source_files_unused? | `accepted: true` 与原 Task / 首条 Input 的已受理身份 |
| `task_delegation_list_sessions` | cursor?、limit?、planning_state?、execution_state?、latest_turn_status? | 当前主会话委派的 Task 摘要，{items, next_cursor} |
| `task_delegation_get_session` | task_id、turn_id?、cursor?、limit?、input_id? | 简明状态及结果摘要、当前执行事实、所选轮次的正式回复分页与输入回执 |
| `get_trigger_run_result` | notification_id? 或 cursor? | [同一目的群已送达的定时任务和 Hook 执行记录](trigger-notifications.md#在群里追问一次执行) |
| `task_delegation_supplement_task` | task_id、user_requirements?、attachment_ids?、attachment_paths?、source_files_unused?，文字和附件至少提供一项 | 原 Session 新 Input 的身份及当前状态 |
| `send_task_detail_link` | task_id、可选 text | 平台生成授权链接并发往当前外部渠道；只返回投递状态。用户轮限本对话任务、不做业务去重，回告轮限本次任务、检查有效链接与待确认投递 |
| `select_artifacts_for_delivery` | 有序 artifact_ids | 将获准版本绑定到本轮回复和各自原渠道目标 |
| `task_delegation_supplement_todo` | task_id、expected_version、instruction?、attachment_ids?、attachment_paths?；正文或至少一项附件 | 修改未启动待办；正文全量覆盖，附件追加 |
| `task_delegation_stop_session` | task_id | 目标 Session 当前执行概况，沿现有 stop 语义受理与收尾 |
| `task_delegation_create_todo` | instruction、title? | 保存未启动待办，无执行Input |
| `task_delegation_list_todos` | cursor?、limit?（最多 20） | 本会话有权查看、未启动且未归档的待办摘要；只读 |
| `task_delegation_start_todo` | task_id、expected_version | 显式启动，重验模型及权限，唯一首Input |
| `task_delegation_cancel_todo` | task_id、expected_version | 只取消未启动待办，不停止运行任务 |

状态筛选、输入版本CAS和事实回执以[最新待办与回执规范](chat-planned-tasks.md)为准。执行中任务的版本核对与去重均由 Manager 完成；待办补充使用 task_delegation_supplement_todo。

主对话工具以 `task_id` 识别同一业务任务。创建、列表、查询、补充、停止、发详情和内部任务回告沿用同一值；Manager 按来源身份与上下文映射到执行 Session。执行 Session 不再出现在新工具清单或模型回执中；平台内部、登录态 Web REST 仍保持 Session 契约。

工具名称与输入格式见机器契约，后文说明行为时省略统一前缀。调用遵循标准 MCP tools/list、tools/call 和工具结果结构；业务结果按实际兼容版本以结构化内容交付，并提供必要文本摘要供 Harness 理解。下面 JSON 只表示业务参数和结果，不是自行定义 JSON-RPC 外层。[MCP 工具规范](https://modelcontextprotocol.io/specification/latest/server/tools)

### 创建与追加

创建和追加均从服务端核验本次来源用户输入。来源 ID 由 Manager 保留，用于关联、溯源及核验；Worker 的新输入只包含委派说明和选中的文件引用，不自动注入整条来源消息及其附件清单。附件选择、无关附件的 `source_files_unused` 声明及确定失败后的纠错约束见[任务委派的来源与重试](../../docs/spec/async-inbound-attachments.md#任务委派的来源与重试)。

普通任务创建用 `user_requirements` 写完整交接（不是对话摘要），普通任务补充的同名字段只写本次新增、替换、撤销或补充事实；只补附件时可省略正文，至少一个附件列表须非空。旧 MCP 调用传 `instruction` 仍兼容，同时传新旧两个字段会拒绝。Manager 内部与持久化保持原有输入字段，规范化后参与相同的去重和授权。

未启动待办用 `instruction`。改正文前，以 `get_session` 读取最新完整正文（必要时分页）与 `planning_version`，合并本次变更，保留未改的要求和限制，用 `expected_version` 提交完整的新正文。仅补新附件时省略正文，旧正文与附件不丢失；补充本身不启动待办。用户同时明确要求修改后启动时，可以按[待办启动版本规则](chat-planned-tasks.md#工具)使用同一未启动待办的非重放成功回执返回的新版本。版本冲突先重读合并，不能只换版本号重试旧正文。已有待办不会迁移；首次修改时以当前已保存的完整说明为基线。发布此语义变更时，先让对话运行时刷新工具目录，避免使用仍提示「追加」的旧目录提交正文。

普通任务补充此前名为 `task_delegation_send_message`、正文参数为 `text`；新 MCP 清单仅提供新契约，已有 Web 历史事件仍按补充任务展示。

修改会话定时计划的任务内容时，先读取原计划，把变更合并进完整的 `instruction` 后提交；它会整段替换原说明，只影响以后触发的任务。只改时间或启停时不传 `instruction`。更名不改变补充的权限、投递方式或回执。

两种正文入参沿用[Input 文本校验](session-api.md#1-路径身份与共同约定)，title 沿用 Session 标题约束；task_id / turn_id 为 UUID，未知参数拒绝。mode 固定 task，不接收临时模型、岗位指令、指定 Skill、插件账号、Sandbox 或回报地址覆盖。

调用 task_delegation_create_session 的参数示例：

```json
{
  "user_requirements": "检查项目启动方式，实际验证后给出操作步骤和遇到的问题。",
  "title": "验证项目启动"
}
```

立即创建成功的 MCP 回执（立即查询仍返回完整执行概况）：

```json
{
  "accepted": true,
  "task_id": "55555555-5555-4555-8555-555555555555",
  "input_id": "44444444-4444-4444-8444-444444444444"
}
```

回执只表示已持久受理，不表示模型已启动或工作完成。不会返回瞬时执行状态，请在需要时使用查询工具。相同来源输入和相同参数的获准重放仍返回原 task_id 与 input_id。已保存但未启动的待办、失败和未知结果不使用此回执。事务提交后才唤醒既有分配机制，通知丢失可由 Backend 重新发现待办，不重新创建 Task。环境在首次执行时由现有生命周期用例取得，不在 MCP 受理事务内启动 Pi / Runner。

supplement_task 将补充文字、有序 attachment_paths 或二者作为原任务的新 Input，沿用 steer。Manager 按当前已授权来源输入、目标和内容去重，并在提交事务内核对版本。补充问题、停止后继续和故障后“继续”均不创建新 Task / Session，故障后按原生加载机制执行新 Turn。另起一件工作才再次调用 create_session。

### 查询与分页

主对话 MCP 与 Web API 的返回独立。list_sessions 只返回本对话委派任务的 task_id、标题、当前状态、待办状态/版本及创建时间，不返回内部 Session、配置或正文。每页最多 20 项；更多用 next_cursor，不把分页用于轮询。

get_session 默认不读取消息事件。summary.status 与 summary.status_text 是当前任务状态，summary.result 仅对应所选轮次，包含 turn_id、turn_status 与可能的未知工具结果标记。已完成且无未知结果时可有一份安全预览，最多 1200 字符且受编码字节预算限制，截断有标记。还返回必要输入修订、输入回执、当前执行/停稳状态、所选轮次的补充回执，以及当前获准交付的产物候选；不返回原始 Session/Turn/Input、内部配置、工具事件或日志。待办仍可读取原要求、planning_version 和可用操作，较长要求用 next_cursor 继续。

明确需要所选轮次的正文时传 include_messages=true；续页直接传 next_cursor（仍支持此前签发的结果游标）。正文只含已提交的 agent.message，省略重复的摘要预览。每页最多 20 条，正文预算 12 KiB、单次投影预算 32 KiB。单条超长文本按 Unicode 边界跨页，按同一 seq 与 continued/continues 重组。游标绑定主体、来源对话、目标任务、轮次与事件高水位，每页重新鉴权，不与 SSE 游标互换。旧轮次结果不能当成当前执行结果，当前无回执不代表未写入。

新建回执未知时，先用 list_sessions 或 list_scheduled_tasks 在当前范围查找，不因查无匹配就另建。事项变更未知且目标已核对时，先用 work_item_get_current 查询；明确版本冲突仍保留原结构化冲突回执。

### 停止

stop_session 不带 request_key，每次覆盖当时目标 Session 已受理的工作，包括属于它且落在停止范围内的后台命令。复用 Session.stop 的边界、202 / 200 对应受理与收尾语义，但 MCP 返回的是工具结果，不把 HTTP 状态码当作另一套业务状态。没有 active_turn_id 也不能忽略后台进程；返回 stopping / blocked 时不能告诉主会话已停稳。

停止原主 chat 不自动停止已经委派的 Task；归档主 chat 不级联归档任务。归档 Conversation 则先关闭整个范围的准入，再按既有规则收尾所有关联 Session。单任务停止不释放共享 Sandbox，不影响其他任务，也不改写已经完成的外部操作。完整规则见[停止与归档](../../docs/architecture/conversation-lifecycle.md#停止与归档)。

## 5. 原子受理、去重与并发

Manager 以服务端核验的来源 chat 和当次 Input、创建参数的规范序列生成稳定去重键。同一来源 Input 和相同参数复用原 Task、Session 和首条 Input；不同参数或后续用户输入可创建新任务。已进入 Backend 的请求绑定其当时授权的 Input，写入事务持锁复核来源，避免请求处理跨轮授权。

立即建任务沿用[Input 必要去重](session-api.md#input-提交的必要去重)及其持久化边界。已启动任务的追加同样由 Manager 生成去重键。待办和事项补充保留各自工具约定的 request_key。JSON-RPC id、MCP 连接身份和公开 tool_use_id 不作为去重依据。

同键同内容复用原 Task / Session / Input 并返回对应工具的回执；同键不同内容报告 idempotency_conflict。含首条 Input 的 Task、Session、来源关联及轻量去重引用一起提交，任一步失败整体回滚，不留孤立 Task。权限在去重返回时仍重验；已受理工作后来归档或停用不允许被重建成另一份。

创建、追加、领取与父 Conversation 归档按现有 Manager 事务及锁顺序互斥，不能仅在 MCP 请求入口检查一次再无条件写入。父级先关闭准入时拒绝新建 / 新输入；创建先受理则纳入父级收尾。并发委派产生独立 Task/Session，但首次环境创建仍只登记同一 Conversation 的一个共享环境；首版固定在其管理 Engine / 宿主，容量不足排队。

MCP 请求超时、断流或取消请求本身不能证明事务回滚，也不自动停止已受理任务。提交结果未知时先按对应工具的重试边界处理。立即建任务的无键重试限同一来源 Input 和相同参数。跨输入或遇到旧工具仍要求 request_key 的版本，应先查询已受理任务。任意 Backend 副本都须能核验原关系与去重事实；不以本机内存作为成功提交的唯一记录。

## 6. 轮次回报与主会话唤醒

**2026-11-17 增量设计，已接入，验收范围见专项设计**：每个 task Turn 结束均生成可靠回报，包括需要用户确认的回复。回报进入来源主 chat 的队列，轮到时独立执行，空闲时唤醒。`supplement_task` 的输入方式为默认 steer、可选 queue。具体语义和兼容要求统一见[引导输入与任务轮次回报](session-input-and-task-report.md)。下文可信来源、去重及归档边界继续适用；静默 append_assistant 不承担本次主动回报。

MCP 的创建响应与异步执行结果是两次不同事实。create_session 已返回后，不再把后续结果追加成该 tools/call 的第二个最终响应，也不假定 Pi 支持任意服务端唤醒。

1. 创建时持久记录来源 chat Session 与目标 Task / task Session。
2. Manager 观察已提交的 Input / Turn 和正式消息事实；正常轮次结束可产生“本轮已处理”的回报，不自动宣称业务 Task 已完成。
3. 回报内部持久化来源 chat、目标 Task/Session/Input/Turn、可靠结果引用及回报类别；新模型回告 JSON 只提供业务 task_id 及具体 Turn/Input 引用，不提供底层 session_id。Task 业务完成事实须由所属业务规则另行确认，不能借工具 RPC 或一次 Turn 的 completed 判定。
4. Manager 通过整体对话模块的可信回报入口投递到原主会话；如何进入原生上下文、是否唤醒总结和如何展示，与整体会话设计对齐，不在本模块伪造用户 Input、system 指令或工具执行结果。

回报按来源 chat、目标 Turn 和回报类别保存稳定去重身份，重复事件、断流或投递重试不重复追加 / 唤醒。后续追加 Input 有自己的 Turn 和回报，不复用首条输入的完成标记。未知工具结果后来查清属于核对更新，不再次伪装成同一轮的首次完成。高频工具进展、思考与 delta 不逐条触发主会话模型调用。

**静默追加不等于唤醒。** 现有 append_assistant 设计只保存上下文，不调用模型；如果产品需要主动总结，必须对接另一项已明确的正常对话触发能力，不能把静默追加成功当成已经回复用户。未接通主动回报时，MCP 查询链路仍可用，但不能宣称“自动回主会话”已交付。

来源主 chat 归档后不恢复它、不暗中创建替代主会话；回报保留在有权读取的业务记录中，按整体会话策略处理不再可投递的目标。Conversation 归档仍允许执行收尾事实入库，但不因此重新开放新聊天或任务。回报目标只能来自可信来源关联，不能由任务文本或工具参数指定任意会话 / URL。

## 7. MCP 结果、错误与事件

工具返回遵循固定版本的 MCP 结果结构，不把平台资源 HTTP 响应原样套在协议外层。业务参数、权限、状态或去重冲突以适配后的工具错误结果表达，提供稳定 code、安全 message 及必要 request_id；JSON-RPC 结构或不存在的工具等协议错误按 MCP 处理。HTTP 层认证失败仍使用相应 HTTP 认证响应。

| 场景 | 语义 |
| --- | --- |
| 创建 / 追加成功 | 工具成功，返回已受理资源；不等于执行完成 |
| 查询到 Turn failed / interrupted | 查询工具本身成功，资源表达真实失败，不把它变成查询失败 |
| 无权读取、跨归属或关联不匹配 | 沿既有资源可见性策略隐藏目标，不泄漏其他任务 |
| 员工停用、Conversation / Session 归档 | 复用既有准入错误及停止 / 读取例外，不自行放宽 |
| 同 key 不同内容 | idempotency_conflict，不创建第二个 Task 或 Input |
| 子会话仍 stopping / blocked 或有后台进程 | 返回真实概况，不以工具返回成功声称已停稳或可回收 |
| 当前范围不支持跨员工 | 不展示为可用目标，也不默默改为给自身执行；错误码在正式契约明确 |

主 chat 对这些 MCP 的调用仍投影为 agent.tool_use / agent.tool_result；子会话自己的消息、工具、Input 和 Turn 沿[平铺事件协议](session-events.md)，不另造 task_delegation.* 事件 type，不把 MCP request_key 当成事件身份。任务回报的业务载体与唤醒契约由整体会话设计明确，不为本模块先增一套事件流。

## 8. 与整体设计对接及验收

本模块只依赖三类明确接口：可信来源会话及运行授权上下文、既有 Manager Task/Session 创建与输入 / 查询 / 停止用例、结果回报及主会话对话触发入口。它不重新定义 Conversation、Task 生命周期、跨员工环境、文件资源或自动记忆。

后续契约阶段需要固定：工具 JSON Schema 与输出预算、运行凭据签发 / 撤销及 Pi 原生挂载证据 的内部作用域映射、查询分页字段，以及可靠回报到上下文 / 唤醒的接口。跨员工目标仅在对应整体归属与授权设计就绪后启用；这些集成项尚未验证，不能以本次文档落盘表示已实现。

按实际启用工具验收：

- 主 chat 发现 / 创建 / 查询 / 追加 / 停止形成闭环，普通 chat 按本轮授权使用共享 Runner 和员工能力，task 不默认递归委派。
- 受理事务同时建立 Task、唯一 task Session、首条 Input 及来源关系；断流与双副本同键重试只得到原对象，同键不同内容冲突。
- 同一来源输入内，参数相同的立即创建请求并发或响应丢失后重试，均返回原任务。后续用户输入中再次请求可创建新任务。旧授权请求不得跨输入提交。去重重放仍重新授权。
- 同 Conversation 并发任务共享唯一环境和首版宿主，但上下文与工具授权各自独立；容量不足不创建第二个环境。
- 原任务追加问题和故障后继续保持 Task/Session 身份，轮次和后台进程状态如实表达，Turn 完成不自动变成业务完成。
- 停止主 chat 不误停 Task，停止 A 不影响 B；无活动 Turn 的停止仍收尾后台进程；父归档与创建 / 追加竞争不漏准入。
- 查询按当前权限分页，无详情越权或假完整正文；重复完成事件不重复回报，静默追加不冒充自动回复。

本期已执行真实 MCP/Pi/Manager/Engine/Runner 联调、来源隔离、同键并发、跨员工拒绝和停止后撤权回归；模型为确定性协议服务，运行说明见[最小会话底座运行说明](../../docs/operations/minimal-agent-runtime.md)。

## 模块归属与部署边界

本工具集是内部主 chat → Manager 的委派能力，源码归 `internal/manager/mcp/taskdelegation`，不是 `webgw/mcp` 对外业务 MCP。外部 Webhook 和个人 Agent MCP 均只在 `webgw` 下预留，不能复用内部委派凭据。

本次仅调整 package 归属，仍使用同一 Backend 进程和 HTTP listener，`/mcp/task-delegation`、六工具契约及授权行为不变。目录分离不提供网络隔离；公网代理应排除此路径与 `/api/internal/v1/`，内部 Engine 保持可达。独立内部 listener 尚未实施，详见[系统模块边界](../../docs/architecture/system-modules.md#远程-mcp-接入边界)。

对话中明确要求按时间自动执行的工作另见[主对话定时任务](chat-schedules.md)，不应保存为手动待办。


`get_trigger_run_result` 与 `select_artifacts_for_delivery` 是当前 MCP 公布的名称。旧名称 `trigger_task_get_result` 和 `artifact_select` 不再列出，已有 MCP 调用仍映射到新名称，并应用同一参数校验和授权。
