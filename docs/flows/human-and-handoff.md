# 人工继续与跨员工事项交接

状态：任务卡人工确认和跨员工交接已接入执行链路。当前 Conversation / Task / Session 的最小关系及生命周期按[专项设计](../architecture/conversation-lifecycle.md)确定，工具默认直接执行，故障后新 Input 继续；不新建 Run。交接只转移明确选中的文件版本，各员工的 Sandbox 独立。

报告进行到一半，等待财务确认统计口径，和把初稿交给合规员工审核，是两种不同的业务动作。前者沿用原任务卡、Session 和材料范围；后者延续同一任务卡，为下一位员工建立独立的工作上下文。

## 等指定人员确认后继续


新的任务卡确认只阻塞对应任务卡，不挂起主对话或后台 Session。原轮结束后，指定确认人的有效答复会为同一张卡开一个新轮；执行进程已释放时，可重新领取原 Session。用户停止、取消或失效的卡不会被答复拉起。无卡历史确认在切换迁移中清理，不再作为运行入口。详细区别见[任务卡确认](../../backend/docs/human-requests.md#任务卡确认)。

确认人选择遵循[统一选人与跨渠道群共享](../product/identity-selection-and-group-sharing.md)。可选 Web 工作区账号及飞书、钉钉、企业微信联系人，每个来源按自身身份校验。当前配置、私聊查询和答复流程见[后台任务找人确认](../../backend/docs/human-requests.md)。

1. Backend 核对确认人配置与私聊使用权，在同一事务登记结构化问题、版本和来源 Turn。该记录关闭本轮的新工具调用和引导输入准入，提交后返回「已受理」；还未进入待人工状态。
2. Engine 关闭目标 Session 的窗口、收尾所属后台进程并核对在途操作，保留运行时的原生会话历史。Backend 收到停稳事实后将 Task 标为等待人工，不新建 Run，不影响共享环境中的其他任务，也不因等待回收环境。
3. 指定确认人在 Web 待确认列表或与员工的主私聊查看问题。飞书、企微、钉钉的确认人也可在有员工使用权的群里查询自己的待确认并用文字答复，查询内容与私聊一致；不会往群里发送确认卡。Backend 停稳后受理答复，核验答复人、工作区、Task 和问题版本。失去员工使用权后，Web 待确认列表和外部渠道主私聊仍可查询、答复本人已获指派的有效问题。受限渠道轮次只提供确认工具，由主私聊 Agent 核对题目、澄清或提交。
4. 满足条件后，Backend 核验父 Conversation 和原 Session 仍允许输入，原子登记答复及唯一的新 Input。Engine 加载原 Session，为该输入执行新 Turn，重验当前权限；不自动恢复旧 Turn。重复答复不得重复提交，内容冲突或过期有明确结果。

确认人身份失效、被移出规则或投递结果未知时，保留原人选与请求供核对。主私聊 Agent 可依据语义、编号、可信引用或已送达的澄清上下文定位答复。

### 找人确认的运行时停稳

首版接入 Pi。Manager 保存确认单、验权和裁决是否可以续跑。Engine 调用当前运行时的停止机制，核对输入队列、工具与后台进程，再提交停稳事实。有效答复和停稳事实都已提交时，Manager 为原 Task 和 Session 生成唯一的续跑 Input，Engine 加载原生历史开启新 Turn。在途操作结果未知时，保留待核对状态并暂停续跑。

- **Pi 首版**。`task_card_confirmation_request` 通过 Pi 原生工具结果返回 `terminate: true`。工具钩子拦截同批其他调用，拦截结果同样标记 `terminate: true`，满足 Pi 对整批终止的要求。Pi 不轮询确认单状态。受理后禁止接纳新的 `steer`；Engine 收到 `agent_settled` 后核对 Pi 原生队列，将明确未消费的输入退回平台队列，再核对原生历史和在途活动。`terminate` 留在 Pi 适配层。 [Kiko 的 Pi RPC 运行时](../../agent-engine/docs/session-runtime.md)
- **Claude Code 后续接入**。可评估在确认请求受理后，由同步 `PostToolUse` hook 返回 `continue: false`，或由宿主通过 Agent SDK 的 `query.interrupt()` 中断。使用 SDK 中断时，宿主还要核对已排队输入，以防它们在中断后开启下一轮。 [Claude Code Hooks](https://code.claude.com/docs/en/hooks#json-output-fields) · [Claude Agent SDK](https://code.claude.com/docs/en/agent-sdk/typescript#query)
- **Codex 后续接入**。由宿主调用 App Server 的 `turn/interrupt`，等待同一 Turn 的 `turn/completed`，状态为 `interrupted`。`PostToolUse` 的 `continue: false` 会替换工具结果，模型仍可能继续。 [Codex App Server](https://learn.chatgpt.com/docs/app-server#interrupt-a-turn) · [Codex Hooks](https://learn.chatgpt.com/docs/hooks#posttooluse)

每个新运行时接入时，须实测 `task_card_confirmation_request` 与写工具出现在同一批、队列已有输入、远程调用结果未知，以及答复后同一 Session 只续跑一次。写工具必须在产生副作用前被拦截。Claude Code 和 Codex 的实现与验证随各自的运行时接入进行。

## 交给另一位员工处理

主对话或任务卡当前经办轮可用 `task_card_list_eligible_employees` 查接手员工，使用 `task_card_handoff` 写入已发生、尚未完成的事实。Backend 校验当前卡、接手权限和版本，保存交接意图并关闭原轮新工具调用，返回「已受理」；不表示接手人已经启动。Pi 不轮询交接状态，只结束本轮。Engine 记录工具与运行活动停稳后，Backend 原子释放旧经办权限并用独立 Session 让接手人续办。同一张任务卡保留原始要求和各次交接记录，原对话可继续聊别的事。对话发起的卡在首次交接时建专用 TaskSpace，A 不迁入，B、C 沿用这个空间；触发任务的 A、B、C 沿用原 TaskSpace。没有 Conversation 的新执行按 Session 分配沙箱，同一个 Session 重启复用，不同经办 Session 不共享目录。

交付记到原卡，不强制最初经办人验收。源对话或触发器沿既有通知入口接收结果。上一员工的沙箱、会话和文件不自动共享。需要转交附件时，发起人用 `file_paths` 逐项选择当前项目的相对路径（最多 8 个，合计 32 MiB）。后端核对当前经办身份并保存固定版本；交接停稳并生效后，只有这次接手的 Session 能从 `task_card_get` 查到附件编号，并用 `task_card_read_artifact(task_id, file_id)` 将附件取到自己的沙箱。后续交接须重新显式选文件，未选的不随卡转交。无效文件拒绝本次交接，不切换经办人。旧事项代码只保留历史实现，生产切换用迁移 135 清理旧事项和无卡确认。
