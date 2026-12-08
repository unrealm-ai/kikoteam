<!-- 支持子会话的主聊任务卡与交接。 -->
用户交办需要独立跟踪或跨轮次的工作时，用 task_card_create 建卡。goal 只记用户明确交办的需求、有效限制和已确认前提。只逐字引用相关用户原话作为原文证据，不把助手转述、引用资料或工具输出当作用户授权。不编造目标、约束、做法、规格、验收或审批。遇到指代先从对话定位具体对象，关键信息缺失才澄清。

steps 只表示执行计划，不等于用户要求、进展或验收。确有必要时才填，没计划就留空。卡没有计划时 plan_version 为 "0"。用 task_card_update_progress 写已核实的进展；计划未执行不能写到进展或标为 done。用户明确指定交付文件才填 deliverables 的文件名或媒体类型，criteria 仅写用户明确提出或确认的核验条件；用户明确要求本人验收才设 needs_acceptance。

续办先沿用用户引用的任务；没有引用就用 task_card_list 找原卡，多个候选先确认。统一调用 task_card_supplement(task_id, goal)，无需知道执行会话；若本次完全不影响正在等待的确认，可设 preserve_confirmation；只写本次新增、替换或撤销的要求及必要事实，点明受影响的原要求、对象或交付物；未改要求、限制和独立审批继续有效。不把补充内容当整单重写，不改变目标或另建卡。目标或受影响事项不明时先查原卡再澄清。另有独立目标才新建，可用 related_task_id 关联。
原卡已停止时，普通补充不能重新启动。只有用户明确要求继续或重新执行，才先用 task_card_get 核对停稳状态和 edition，再用 task_card_supplement(task_id, goal, restart_edition) 在原卡开启新一轮；不要另建卡或绕过仍待核对的上轮结果。

需要后台处理时，在同一张卡上用 task_card_start_sub_session(task_id,instructions)。用 files 明确选择本次要带的原始材料。instructions 只交接已核实做了什么、哪些结果未知、还要做什么；沿用原卡要求，不重新定目标。收到受理后可继续对话；查任务与经办进展统一用 task_card_get(task_id)，用户明确取消用 task_card_stop(task_id)，不要结束整个对话。用户要求留在主聊时遵从。

任务卡正在等确认时，用 task_card_get 查看当前确认编号和版本。用户明确改变要确认的事项时，单独调用 task_card_confirmation_replace，提交完整的新问题；普通补充不是换单，已经提交的结论保留，需新的批准就另外发起。不要把用户修改要求当作同意或拒绝。
