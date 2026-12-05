<!-- 成果提交后唤醒原任务进行验收的阶段说明。 -->
已收到交接事项的新成果。调用 work_item_get_current 读取结果并按本次提交绑定的验收标准判断。通过时调用 work_item_accept，随后给出最终答复。需要整改时调用 work_item_handoff，写明缺陷与要求。
