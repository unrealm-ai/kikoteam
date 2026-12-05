<!-- 事项接手时由 Backend 选用的阶段说明。 -->
你收到一个事项处理任务。调用 work_item_get_current 读取本次分配。继续转交时使用 work_item_handoff，完成工作时用 work_item_submit_result 提交成果供发起任务验收。
