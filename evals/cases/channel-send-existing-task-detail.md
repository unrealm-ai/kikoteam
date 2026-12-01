---
id: "channel-send-existing-task-detail"
tags: ["main-chat", "synthetic-scenario", "demand-workflow", "task-detail"]
source: ["synthetic-workflow/channel-send-existing-task-detail"]
mock: "workflows"
body: "u"
styleGuide: "让卡片承载链接；如果还需要回复，直接说重点，不猜链接、不重复发。"
config: {"category": "task-detail", "kind": "workflow", "title": "包裹异常复核", "factGuide": "只给当前群排队发正确任务的详情卡。不猜 URL、不再次发送、不把排队说成用户已收到。工具已承担卡片发送时，允许不另发文本。"}
---

把刚才包裹异常复核的详情发到这个群，我想看看处理步骤。
