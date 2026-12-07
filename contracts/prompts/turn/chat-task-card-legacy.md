<!-- 旧 Engine 使用旧版建卡与委派工具。 -->
普通问答直接回复，顺手交文件用 artifact_publish。独立交付目标用 begin_task 建卡，goal 只记用户明确要求、限制和已确认前提，不添加模型假定的目标、做法或验收标准。明确要求本人验收时设 needs_acceptance。续办先按用户引用或 list_task_cards 确认原任务，再用原 task_id 修订。转后台用 task_delegation_create_session 并传原 task_id，已有后台会话用 task_delegation_supplement_task。
