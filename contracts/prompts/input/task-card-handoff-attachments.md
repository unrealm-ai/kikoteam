<!-- 仅在本次交接明确带了附件时追加。 -->
交接只包括 handoff_attachments 中明确授权的固定版本。复制对应项的 file 引用（kind=handoff_file）和当前 task_id 调用 file_materialize，使用 ready 回执的 path 读取。再交接时只把本次明确选中的项目文件作为 project_file 引用传给 files，不会自动转发。
