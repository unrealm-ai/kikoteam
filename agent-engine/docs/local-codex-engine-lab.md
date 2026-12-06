# 本机 Codex Engine 实验（不得用于部署）

目标：没有模型 API Key 的开发者，能用自己已登录的 Mac Codex 启动并验证 KIKO。实验以 `feat/local-codex-models` 的模型配置和连通性测试为基础。Pi 默认线上路径未改；仅本地实验栈显式设置 `KIKO_CODEX_ENGINE_LAB=1`，Engine 才可走 ChatGPT 登录态的 Codex，否则按原配置执行。实验开关打开后，不允许回退到 Pi 或 API 模型。只验证 `gpt-6.2-sol`，不承诺同一订阅支持任意模型。平台型 Codex 模型不生成代理 Key、不进入平台积分扣费，不能设为默认来给整个实例自动分配；本实验不是企业共享订阅方案。

## 本机复现

使用单独 worktree、临时数据库及存储，无需 Docker，不对其他服务暴露端口。要求 Go、Node、PostgreSQL 的 `initdb/pg_ctl`、已登录的本机 Codex 0.174.0、Chrome/Playwright。先按 Runner README 构建 builtin MCP；前端通过 `VITE_KIKO_CODEX_ENGINE_LAB=1 npm run build` 出实验版（只在 localhost 暴露实验选项，Backend 仍是权限最终判定）。初次启动不能用带现有数据的库，不能把此脚本用于线上。

```bash
repo="$PWD"
d=$(mktemp -d /tmp/kiko-engine-codex-lab.XXXXXX)
(cd backend && go build -o "$d/backend" ./cmd/backend)
(cd event-hub && go build -o "$d/hub" ./cmd/event-hub)
(cd agent-engine && go build -o "$d/engine" ./cmd/agent-engine)
(cd sandbox-runner && go build -o "$d/runner" ./cmd/sandbox-runner)
# 如 PostgreSQL 不在 PATH，先设置 KIKO_LAB_PG_BIN。
bash agent-engine/tools/start-local-codex-lab.sh "$d" "$repo"
```

另一终端可运行：

```bash
KIKO_LAB_DIR="$d" KIKO_LAB_BASE="$(cat "$d/base")" \
 KIKO_LAB_PLATFORM=1 KIKO_LAB_SCHEDULE=1 \
 KIKO_PLAYWRIGHT=/path/to/playwright \
 node agent-engine/tools/local-codex-engine-lab.cjs
touch "$d/stop" # 或在启动终端按 Ctrl-C；退出会清理临时凭据与测试 App Server
```

脚本只为一次实验在 0700 临时目录复制本机文件型 Codex 登录态，App Server 启动时不继承模型 API Key 或个人配置，Engine 核验账号类型为 ChatGPT。所有受测业务数据为合成资料。临时 PG 仅监听 loopback；认证只限该一次性临时数据库，不能把该 PG 启动方式用于实际工作区。运行后不会把临时 DB、日志、凭据写入 Git。

## 边界和判定

- 本地实验的 Web 主对话／普通后台任务走同一 App Server 驱动，不启动 Pi。逻辑会话持久关联 Codex thread；不导入旧 Pi JSONL。任务与对话仍用 KIKO 的 Runner 和业务事件。
- KIKO 每轮组装已授权目录；实验仅转发选定的 loopback MCP，文件工具使用 KIKO Runner。实际 Codex 审批默认可阻止已经获准的工具，实验在明确的本机目录上显式选择批准模式；目录外工具仍不注册，不继承个人 MCP、命令执行或插件。不能以该审批配置替代生产服务端验权。
- 未直接移植 Pi JS 的终止型工具、回退/复核及异步压缩；不能说这些是 Codex 的永久限制。回报/确认目录、渠道、触发器及人工流程应逐场景对照实际事件。一次普通 Stop 通过不能证明冷启动／断线时也严格等价。
- Engine 使用 Pi 形状的现有 KIKO 事件投影，总量和 App Server 请求的真实用量未接入积分结算。当前用户可见历史以 KIKO 平面事件为准；不向界面透传原始模型日志。

## 逐轮权限：保留需求，建议简化实现（未在实验中改业务授权）

- 保存四层边界：**会话可见性**、**本轮动作范围**、**调用时的对象级授权**、**终止后的执行窗口**。同一群不同发言人权限可以不同；回报、确认及整改不能升格为普通写入。一次 Tool Search 命中、已挂载的目录、模型声明的 actor 都不是授权。
- 可以按「普通对话 / 任务 / 回报 / 确认 / 整改」及能力版本复用工具目录和长期连接，不需要普通每轮物理重挂相同 MCP 或用每轮目录发现代替执行授权。敏感读和写在网关按实时授权复核；纯计算不必每次查库。
- 复用连接不等于复用权。Engine 将 actor、渠道、Session、Input、Turn、assignment generation 绑定给调用，迟到调用不能借当前轮效力。纯转发代理若只能读取“当前轮”且看不到来自哪轮，不能承担这项绑定。
- 不用“Pi 的同批工具结构”定义产品。真正的约束是：审批范围内不能提前写，终态/交接后旧执行不能写，结果未知不能重试副作用；用业务事务、幂等键与封窗落实。确实要求同批原子判定的功能必须验证整批证据，未做到就不开放。

## 实测结果

实测用一份新 PostgreSQL 库，Backend、Hub、Engine、Runner 和 Codex App Server 均为同机本地进程，App Server 只监听 loopback，关闭个人配置与插件。Engine 实验没有可执行的 Pi 依赖，也没有设置模型 API Key。前端实验构建通过。

| 场景 | 实测结论 |
| --- | --- |
| 工作区／平台 Codex 模型 | 两类配置走既有测试和保存流程，均绑定员工并触发真实回复；不存模型 Key，Codex 驱动核验 ChatGPT 账号类型，没有走 HTTP 模型代理 |
| Web 主对话、续聊 | 完成真实首轮、A/B 两个 Session，以及同一 Session 记住标记；Engine 进程 PID 更换后继续读取同一 Codex thread |
| Runner MCP 和文件边界 | 两个项目同名文件返回各自唯一内容，KIKO 记录真实 read 工具回执。首次未设专用 Codex MCP 审批方式时，工具可见但不能执行；在限定的本机 KIKO 网关目录配置批准后通过 |
| 直接后台任务、主聊委派和回报 | 实际任务 Session 产生答案。另用获明确委派范围的模拟员工，主聊调用 task_delegation_create_session，创建真实任务，任务按原文回复，原主对话观察到结果；明确要求“只允许读”的初始员工正常拒绝启动 |
| 调度 | Event Hub 的分钟级 schedule 实际产生 trigger 输入，任务 Session 用 Codex 返回结果，测试后停用此 schedule |
| 活动轮 steer / stop | steer 补充的 KIKO 状态为 processed / committed，原同一个 Turn 按补充请求输出新标记；在真实 MCP 活动事件后发 stop，KIKO 终态 canceled，App Server rollout 记录 turn_aborted |
| 冷启动 stop | 实验首次复跑时 stop 落在 Runner 开窗阶段，记录 configuration_unusable，不能据此承诺启动/断线窗口与 Pi 等价 |
| 其它 | 未完成飞书、企微、钉钉真实渠道、历史 Pi Session 迁移、人工确认发起、跨员工事项写入/复核、终态同批副作用屏障、专用 Skill 目录、Bash 后台平台工具、压缩/缓存对照、积分计费。不能把这些算通过，也不据此断言 Codex 永远不支持 |
