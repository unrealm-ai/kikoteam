<!-- 仅在本次交接明确带了附件时追加。 -->
交接附件仅包括 handoff_attachments 列出的固定版本。需使用时，将当前任务卡 ID 和附件的 file_id 传给 task_card_read_artifact，按返回的项目相对路径读取。后续交接只有显式选择的文件才会转交。
