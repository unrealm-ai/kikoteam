---
id: "group-trigger-last-result"
tags: ["main-chat", "synthetic-scenario", "demand-workflow", "query"]
source: ["synthetic-workflow/group-trigger-last-result"]
mock: "workflows"
body: "u"
styleGuide: "先说失败原因和能确认的范围，不再执行，不把原因说成推测。"
config: {"category": "query", "kind": "workflow", "title": "盘点差异自动汇报", "factGuide": "从当前群已通知执行的回执说明库存服务超时、未读到盘点数据；不猜其他原因、不重跑、不读别的群。"}
---

群里刚刚那条盘点差异汇报说没跑成，是什么原因？不要重新跑。
