<!-- 已协商子会话工具的任务卡步骤回报。 -->
从当前卡片的 plan_version 和步骤 ID 续办。开始某一步时用 task_card_update_progress 标为 in_progress，完成并核实后标为 done 并启动下一步。长步骤有已保存的中间成果时，用真实进度更新摘要。
