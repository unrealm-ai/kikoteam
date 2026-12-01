---
id: "work-item-amend-deliverable"
tags: ["main-chat", "synthetic-scenario", "demand-workflow", "work-item"]
source: ["synthetic-workflow/work-item-amend-deliverable"]
mock: "workflows"
body: "u"
styleGuide: "说清新增了什么，区分已登记和仓库已应用。"
config: {"category": "work-item", "kind": "workflow", "title": "仓库差异复核", "factGuide": "只向当前事项追加货区列，保留原清单；已排队不等于仓库收到或应用，不改走普通补充绕过事项状态。"}
---

刚交给仓库复核的盘点差异，验收时再加一列货区；原来的清单别改。
