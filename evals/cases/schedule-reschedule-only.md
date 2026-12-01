---
id: "schedule-reschedule-only"
tags: ["main-chat", "synthetic-scenario", "demand-workflow", "schedule"]
source: ["synthetic-workflow/schedule-reschedule-only"]
mock: "workflows"
body: "u"
styleGuide: "只交代巡检从周一改周三，日常清单和内容不动。"
config: {"category": "schedule", "kind": "workflow", "title": "工单周巡检", "factGuide": "只改周巡检的未来时刻，从周一到周三九点。巡检内容、上海时区和另一条每日清单都不变；不立即运行。"}
---

周一早上九点那个工单巡检改成每周三上午九点。查什么不变，另外那个每天的工单清单也别动。
