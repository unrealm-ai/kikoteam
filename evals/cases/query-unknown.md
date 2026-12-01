---
id: "query-unknown"
tags: ["main-chat","query"]
source: ["historical-50/query-unknown"]
mock: "historical"
body: "u"
styleGuide: "直接说上次是否产出结果未确认；必要时补一句本轮状态，不堆术语或擅自重新发起。"
config: {"category":"query","title":"告警复核","status":"unknown-result","expected":{"pattern":"未知|还.{0,5}(确认不了|不确定)|无法确认|未核实|待核对","flags":""},"kind":"query","history":"linked","tool":"task_delegation_get_session"}
---

上次告警复核有结果了吗？如果还不能确定，也告诉我一声。
