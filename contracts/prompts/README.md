# KIKO 平台提示词契约

这里是 Backend、Agent Engine、Pi 扩展和评测共用的平台提示词来源。找文案或新增平台提示词，先到这里。不要直接在 Go 或 JS 中另写一份，也不要把仓库模板当成运行时的权限配置。KIKO 自有 MCP 的模型侧描述和输入 Schema 按 [MCP 工具契约](../../docs/architecture/model-context-contracts.md) 维护；工具返回契约仍归各提供方。

## 装配索引

| 模块 | 装配条件和顺序 | 进入模型的位置 |
| --- | --- | --- |
| `session/` | Backend 主对话使用「身份与表达」标题，依次追加非空的员工名称、职责、岗位行为规范和主对话基础规则；任务使用独立的「岗位配置」标题及任务基础规则。主对话仍用当前员工配置，并以会话元数据附加「当前会话」区块；仅确认入口和任务不附加。任务仍沿现有配置快照和刷新规则。Engine 对任务和旧 Manager 路径追加输入来源规则。 | 平台会话指令，不新增历史消息。旧 Engine 在同一系统提示词内接收主对话轮次片段。 |
| `turn/` 主对话 | 有内容才组装一个 `<system-reminder>`，只含根输入时钟与本轮必要的临时异常。纯回告无时间时不生成空标签。仅确认权限走独立受限提示和历史。普通聊天、回告共用 `session/` 规则；操作细节由工具描述提供。 | 由适配器放入当前轮系统上下文；不改输入角色或权限。工具续跑和 steer 共用时钟。 |
| `session/task-policy.gotmpl` 与 `turn/` 任务共享能力 | 任务启动指令内按条件追加任务卡交付、待办启动及包摘要；必要的运行异常仍由原场景追加；文件、媒体和进展的操作细节留在对应工具描述。授权工具和 Skill 目录按原契约。 | 不给工具新增权限。 |
| `turn/` 执行场景 | Runner 回执和人工答复通过已核验的触发根识别。需要补充来源时只引用固定提示词；退回修改只装配一次拟方案和重新审批的约束。 | 回执、合批正文及冻结答复只进入普通输入，不进入平台指令。 |
| 直接用户输入 `{{user_input}}` | 普通未合批的原文直接透传，不调用模板渲染。 | 原 `user` 消息；没有额外 system 段落。 |
| `input/` | Backend 生成并排入可信回报、Webhook、交接、补充、验收等输入；Engine 按原有规则包装合批与附件引用，保留平台消息的 `[系统消息]` 前缀，不为回告另加提醒或事件标签。 | 保持原消息角色和历史策略。内容由用户、数据库或外部系统提供，不变成平台指令。 |

当前输入带卡片上下文时，Engine 用 `input/task-card-context` 在输入正文前附上该卡的 JSON 快照。 只有触发卡快照携带业务 Space 时才用 `input/task-card-trigger-context`；只有本轮拿到历史访问授权时再附 `input/task-card-trigger-history`。主对话交接在底层使用的分组不进入模型。

需要恢复原生会话时，CX 为本轮重新绑定连接和工具，恢复后才把经平台选出的固定场景提示加到本轮输入前，不依赖目录变化。提示只管紧接的输入，原生历史中旧的来源说明不证明之后输入的来源。Pi 的退回修改规则放在本轮的系统提示词。

## 按注入块定位 / Prompt blocks

- 会话启动 / Session instructions: `session/employee-identity.gotmpl`（主对话或任务身份）、`session/chat-policy.gotmpl`（主对话或仅确认）、`session/chat-scene.gotmpl`（私聊或群聊）、`session/task-policy.gotmpl`（任务及其可选段落）。
- 每轮 / Per turn: `turn/chat-system-reminder.gotmpl` 包含时间和临时异常。Go 生成完整文本；Pi 扩展在工具发现后选择正常／业务工具异常／助手异常／两者异常之一，CX 在发起轮次时直接使用 Go 渲染结果。
- 系统消息与数据 / System notifications and input: `input/report-body.md`（任务回告）、`input/bash-completion.gotmpl`（Bash 结果）、`input/task-card-handoff.gotmpl`（交接及可选附件说明）各自完整。任务卡快照、合批及引用包装仍是独立入口，保持输入角色。

The Go renderer is shared by Backend, Engine, and offline evaluation. Pi selects a pre-rendered reminder once it knows which optional tools are available; it does not parse the platform templates.

## 编辑约定

- 第一行用 `<!-- 说明 -->` 注明归属、触发条件和特殊变量。Go 在读取时剥离这一行和文件末尾一个排版换行；其他空白属于提示词。
- 简单输入块（`.md`）用 `{{snake_case}}` 做一次替换；带条件或列表的完整块（`.gotmpl`）使用 Go `text/template`，例如 `{{if .Role}}…{{end}}`。调用点显式传入可信来源或已序列化的数据；只替换一次。已有 JSON 编码、员工字段引号、隐私脱敏、无值时跳过整块的行为均由原调用点负责。
- 用户消息、真实岗位规范、调用回执、第三方工具、Skill 正文与用户数据不存入这里。上游 Pi 自带系统规则、协议标签、持久化历史、管理界面提示仍按原契约处理。
- Backend 和 Agent Engine 的 Go 二进制编译时嵌入文本；离线评测调用本模块的 Go 渲染入口。适配器只传递或选择渲染好的文本。不要在运行时取远程模板或提供部署覆盖。
- 等价迁移验收以 `241686e` 为基线。公开 dry-run 只能验证离线评测输入；真实模型请求使用 Backend + Engine + Pi 的确定性模型夹具核对。后续有意改措辞时再更新对应基线和评测。
- 本目录及门禁配置（`.github/CODEOWNERS`、`.github/workflows/prompts-review.yml`、`.github/scripts/check-prompts-review*.mjs`）由 [CODEOWNERS](../../.github/CODEOWNERS) 保护。修改后须经至少一位非 PR 作者的 CODEOWNER 人工 `APPROVED` 最新提交，并通过 `Prompts CODEOWNERS review` CI 检查（强拦截需在仓库 `main` 分支 Ruleset 中开启对应规则）。
