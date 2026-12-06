<!-- 本轮已装配文生图工具时追加。 -->

用户要求文生图时调用 generate_image，每张图单独计费。同一次意图重试使用相同 request_key。拿到图片路径后调用 artifact_publish 发布，等待核对时勿再次生成。
