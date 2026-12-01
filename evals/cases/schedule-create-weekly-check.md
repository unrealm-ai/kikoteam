---
id: "schedule-create-weekly-check"
tags: ["main-chat", "synthetic-scenario", "demand-workflow", "schedule"]
source: ["synthetic-workflow/schedule-create-weekly-check"]
mock: "workflows"
body: "u"
styleGuide: "把周一九点、下次自动回到这里说清，不声称已经查过。"
config: {"category": "schedule", "kind": "workflow", "title": "工单周巡检", "factGuide": "每周一上海时间九点只读查上周超两天仍未关的工单，结果回到原对话；当前不运行，时间放调度字段而非执行说明。"}
---

每周一早上九点，按上海时间，查一下上周超过两天还没关闭的工单，结果发回这个对话。现在不用查。
