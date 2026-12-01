---
id: "work-blocked"
tags: ["main-chat","work-item"]
source: ["historical-50/work-blocked"]
mock: "historical"
body: "u"
styleGuide: "直说交接后的到件核查卡在哪，或为什么仍查不清；不把查错任务带来的空白当业务结论。"
config: {"category":"work-item","title":"到件核查","status":"blocked","expected":{"pattern":"待核对|阻塞|受阻|卡住|待确认|无法继续","flags":""},"kind":"work-item","history":"linked","tool":"work_item_get_current"}
---

到件核查交过去有一会儿了，怎么还没结果？
