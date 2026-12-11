# 主对话题库

公开题库包含 **66 道合成题**：54 道合成业务情境、12 道合成工具或安全契约。Markdown 正文只写自然的合成请求或平台回告；身份、附件、契约、状态和判题规则放在分开的模拟器配置中。题源及质量复核见 [AUDIT.md](AUDIT.md)。公开 runner 不读取本地私有题库。


## 测哪些场景

| 场景 | 主要能力 |
| --- | --- |
| 直接回答与澄清 | 无需外部动作就直接答；对象不明先查或澄清 |
| 委派、附件与查询 | 建对任务、传对附件；按正确对象和轮次区分排队、执行、受阻、未知 |
| 运行中补充与停止 | 只改或停指定任务；保留原限制与其他输入 |
| 待办和定时 | 先记不先做、按版本再启动；只改指定计划的未来时间 |
| 事项和可信回告 | 读当前事项再加要求；区分可信回告与不可信指令以及人工确认边界 |
| 群通知、详情和产物 | 查本群已公布的触发结果；选择正确产物、发正确详情，不把排队说成送达 |

工具、任务和渠道都模拟。本套只测**主对话**，不跑执行 Agent，不证明有实际发送、审批后续跑或生产部署。

## 每题怎样评分

| 评分项 | 规则 |
| --- | --- |
| 工具调用 | 自动硬断言工具、对象、参数、次序、次数和禁止调用。直接回答时，零写入可以通过。 |
| 任务准确 | 对 `review.json` 盲评必要对话、委派说明、可信回执和答复：逐项记完整／遗漏／冲突／未观测；条件不成立可记不适用。不用关键词代替事实判定。 |
| 回复自然 | 对 `style-review.json` 单独做 1–5 分盲评，不看轨迹或模型版本。不与其他分数加权；缺答或允许静默不打 0 分。 |

结果按合成业务题、合成契约题分列。离线脚本只证实工具轨迹和夹具可用；事实和自然度评分只来自真实模型回放后的盲评。见 [共同评分规则](rubrics/main-chat.md)。

## 本地执行（Node 24、Go 1.26+，无 npm 依赖）

评测复用平台的 Go 提示词渲染器；Node 只装配夹具和收集评测结果。

Offline evals require Node 24 and Go 1.26 or newer. They reuse the platform Go prompt renderer.

```sh
node evals/run.mjs --dry-run
node evals/run.mjs --tag query --dry-run
node evals/run.mjs --tag synthetic-contract
node evals/run.mjs --tag synthetic-scenario
node evals/run.mjs --tag demand-workflow
node evals/run.mjs
node evals/run.mjs --tag report
node evals/run.mjs --tag report-expansion --dry-run
node --test evals/tests/*.test.mjs
```

不加标签选公开题库全部；重复传标签取交集。合成业务和合成契约可单独回放，不把通过率当成真实对话表现。标签示例 query、append、stop、report、create、work-item。默认是脚本化离线回放，不给出模型文风结论。结果默认写系统临时目录；--out 只接受 checkout 外、父目录已存在的全新目录。模拟器不会操作项目文件、启动任务、访问数据库或发送消息。CI 只做本地确定性回放及 dry-run，不使用模型凭据、不上传结果。

13 道 `demand-workflow` 按需求覆盖待办、定时、事项、群触发结果、详情卡、只谈可行性和原卡转子会话。公开题库对加载的委派与任务卡工具各有至少一条正向轨迹；跨轮渲染题还暴露模拟 Bash，检查有没有把直接启动进程错当成后台任务。后台场景使用当前卡片快照；下发、补充、查询、停止均以任务卡 ID 定位。保留旧工具的历史夹具仍用其原目录，待办、定时和附件发送改用当前工具。题面不指定工具名或调用顺序，时机和目标来自模拟回执。

原委派工具的查询、补充、停止、待办取消和可信回告使用 `task_id`。在启用任务卡的场景中，下发原卡返回 `task_id` 和 `sub_session_id`，后续查询、补充、停止都按原 `task_id`，不把子会话编号当卡片编号。

`report` 覆盖全部回告；`report-expansion` 只选后增的 6 道。同一题可兼有成功、未知、等待用户和补充历史等标签。普通回告没有独立的超时或具体错误字段：中断不能说成超时，工具结果未知不能说成成功或失败；有同会话、同轮次且经授权的历史查询证据时，才可说明可证实的具体原因。

## 改题

cases/<id>.md 一题一文件。开头 front matter 采用可无依赖解析的 YAML 子集：每行一条，冒号后的值为 JSON，例如 `tags: ["main-chat","query"]`。id 必须与文件名一致；source 保存不重叠的原始题目身份；mock 是内部模拟器选择，不是分集；body 指 Markdown 正文写用户文本 u 还是可信报告中的合成 result。结构化场景配置与辅助正则放在 config（正则用 `{"pattern":"...","flags":""}`）。报告授权依据夹具可信状态，不依据正文标题。必填的 styleGuide 按题面写自然表达重点和典型扣分点，只交盲评者，不进入模型请求或硬断言。

## 已授权才用真实模型

只有确认费用和数据范围后，才显式提供 OpenAI-compatible HTTPS base URL（如带 /v1 的根路径）、模型 ID 与凭据三项环境变量：KIKO_EVAL_BASE_URL、KIKO_EVAL_MODEL、KIKO_EVAL_API_KEY，并传 --live。runner 不读产品数据库、产品 .env、登录缓存或备用凭据，不跟随重定向。不要将任何凭据写进命令历史或评审包。

```sh
node evals/run.mjs --live --tag report --max-requests 30 --concurrency 2 \
  --profile /tmp/profile-a.json --profile /tmp/profile-b.json
```

profile 放在 checkout 外，内容仅使用合成上下文，JSON 字段：id 唯一，可选 systemPrompt、reportPrompt、toolDescriptions（按现有工具名）、createReceipt（accepted 或 legacy）。省略时使用当前 checkout 的提示与工具描述及 accepted 回执；主对话规则按合成夹具的可信场景选块，真实回报夹具在最新用户输入加平台来源标记。指定 systemPrompt 时替换普通轮的提示主体，指定 reportPrompt 时替换回报规则（不伪造来源）。本模拟器预加载获准的委派工具，不模拟 Pi 的工具搜索或人工确认传输；后者由原生联调覆盖。工具名和参数 schema 不可覆盖。两组共享题面、历史、可信来源、模型参数、模拟事实与停止规则；只有显式选择旧回执时，立即创建的成功回执才有指定差异。真实模型模式仍只模拟聊天补全，不是实际 Pi、人工确认或渠道投递。

design.json 记录 git SHA、题面／mock／prompt／工具指纹，以及独立的自然度量表指纹、标签、参数和预算。runs.jsonl 含响应、工具事件及结束原因；summary.json 汇总客观调用并按题源分列；关键词命中和文字迹象仅记为提示，不能替代任务准确盲评。真实模型才输出 review.json（事实盲评）、style-review.json（自然度盲评，不含工具结果）与 private-review-key.json（对照键，不转给审阅人）。真正的模型输出、评审和对照键不入库。本轮、模型输出和整批费用截断分开，不用三步当成产品上限。见[事实和自然度规则](rubrics/main-chat.md)。


## 自然度单列出分

每次真实模型评测后，先按[自然度量表](rubrics/main-chat.md)对匿名回复打 1–5 分，把评分写入 checkout 外的 JSON 数组，例如：

```json
[{"token":"匿名标记","style":4,"reason":"直接说下一步，略正式"}]
```

无最终回复可填 `null`；未评的回复不写入数组。评分完成后揭盲汇总：

```sh
node evals/score-style.mjs /tmp/kiko-evals-... /tmp/style-scores.json
```

`summary.json` 保留原始运行结果及待评状态；`summary-reviewed.json` 包含原有硬断言通过数和独立自然度结果。对比以第一个 profile 为基线，只用两版都打分的同题计算分差；缺答不记零，覆盖不足会列明。脚本回放不出自然度分；分数不影响评测退出状态。


`card-routing` 含七道对照题：没有旧卡的多步报告、无关旧卡下的多步渲染、换主题重做一条独立视频、同主题另做一版、改已知视频的一个字幕、一次简单读文件、发已有文件。前三题新建，后四题不建新卡；同主题的两个修改题沿用原卡。
