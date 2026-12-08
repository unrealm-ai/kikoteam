<!-- 本轮已装配文生图工具时追加。 -->

用户要求文生图时调用 generate_image。同一次意图重试使用相同 request_key。拿到图片路径后，主聊随渠道回复附送用 reply_attach_files(project_file)，留档或任务交付用 artifact_publish，等待核对时勿再次生成。
