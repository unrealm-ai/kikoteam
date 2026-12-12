# KIKO 模型上下文契约：提示词与工具

平台提示词（主对话、任务、轮次与输入包装）统一维护在 [`contracts/prompts`](../../contracts/prompts/README.md)。调用方按场景选模板和填变量，不在 Go 或 JS 里另写一份。专门解释某工具用途、参数和用法的内容维护在该工具的契约里，不另抄到系统提示词或注册代码。

## 维护位置

根目录 `contracts/` 只存放面向模型的契约，只设 `prompts/` 与 `mcp/` 两个目录。允许在各目录内配套读取、校验和测试，不放模型不可见的运行策略、连接协议实现、凭证处理或内部 API 协议。Engine 和其 Pi 扩展共用的工具执行规则在 [Engine 运行时](../../agent-engine/internal/harness/tool-boundary.json)；本地 Codex 连接记录的读取与校验在 [shared/localcodex](../../shared/localcodex/)。对外或内部 HTTP 协议由服务自己的契约目录维护。

- KIKO 自有工具的模型侧输入定义统一维护在 [`contracts/mcp`](../../contracts/mcp/)，每个工具名一个 `<tool_name>.json`。文件包含 `description` 和完整 `inputSchema`，包括字段说明、类型、必填项和枚举。可选的顶层 `source` 记录仓库内的注册和实现位置；它与 `taskBinding` 都不是模型参数，不随工具定义发给模型。
- 仍在兼容入口提供的历史事项工具按原契约维护，不把同名不同义的历史定义登记为当前工具。员工管理原有的自助权限档案用顶层 `employeeSelf` 声明固定投影，不随工具定义发给模型。
- 注册、参数转译、业务权限、执行和结果契约留在原组件。已迁移的工具从 `contracts/mcp` 读取定义，不接受运行时另写的描述或字段覆盖。迁移分批进行，旧定义在相应工具切换后移除，不维护并行副本。
- Pi 上游工具从固定的上游版本生成，第三方 MCP 从各自的 `tools/list` 获取并按集成规则管理版本；不把两者的定义复制到 `contracts`。Runner 生成的混合目录随 Engine 构建集成保存在 `agent-engine/internal/builtin/catalog.json`，不是手写契约；目录变更需要同时通过 Runner 生成校验和 Engine 加载检查。

## 固定定义，调用时授权

- 平台业务工具和提示词以业务场景为边界，不以 Pi、Codex 等 harness 为边界。同一场景复用同一模板、同一 Schema；引擎适配器只负责注入和调用方式。鉴权凭证和传输元数据不进入模型上下文。

- Runner 文件编辑是运行时适配，不改变业务工具契约：Pi 继续使用从上游移植的 `edit`，内置和本地 Codex 都用同一 MCP `apply_patch` 定义。MCP 仅把补丁正文包进 `patch` 字段，路径属于 Runner 项目，不是引擎当前目录；列目录、搜索、读写和受管 Bash 保持共用。不能用模型可见目录代替已有执行窗口和权限校验。
  - Runner file editing is an adapter-level difference: Pi keeps `edit`; built-in and local Codex share the Runner MCP `apply_patch` contract. Only the patch text is wrapped in `patch`, with paths resolved in the Runner project. Other tools and authorization are unchanged.

- 普通主对话中，同名工具跨渠道、私聊、群聊和轮次使用相同的输入 Schema。工具是否可见、某调用是否获准可以区分场景，但不能用改字段或改必填项的方式代替授权检查。
- 如果任务 Agent 不应选择其他任务卡，可在工具 JSON 顶层设 `"taskBinding": "current_task"`。主对话注册原定义；任务侧使用固定的派生定义，从 `properties` 和 `required` 去掉 `task_id`，不按轮次修改。Manager 在调用时从已验证的执行会话绑定当前卡，校验经办人、版本和状态，不靠模型、提示词或字段缺失来授权。允许选择其他任务对象的工具不要用此标记。
- 发起确认在普通任务和退回整改时使用同一份任务定义；Manager 仍按状态限制整改只能对原卡重新发起审批。生成视频在主对话保留可选 `task_id`，任务侧由 Manager 绑定。取文件时，用户附件仍按附件引用和会话授权解析，只有卡上文件需要核查所属卡和文件权限；附件兜底入口不会因此获得读卡权限。

验收以实际工具目录、模型收到的定义和服务端调用结果为准。核对场景间的 Schema 一致性、任务侧是否移除 `task_id`、跨卡和无权限调用是否照常拒绝；镜像内使用的契约也要随发布打包并验证能加载。
