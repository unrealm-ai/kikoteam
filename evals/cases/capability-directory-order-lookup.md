---
id: "capability-directory-order-lookup"
tags: ["main-chat", "synthetic-scenario", "demand-workflow", "query"]
source: ["synthetic-workflow/capability-directory-order-lookup"]
mock: "workflows"
body: "u"
styleGuide: "先直接回答能确认什么；区分能力目录和实际执行，不使用内部工具名或状态码。"
config: {"category": "query", "kind": "workflow", "title": "查询物流能力", "factGuide": "只查当前会话可委派的目录，不创建任务、不查实际订单。目录显示有查订单物流的工具，但这不是对特定订单、物流平台或外部权限的实际验证。"}
---

下周要接手售后，我想先知道在这个群能不能让你查订单物流。现在不用查任何一单。
