---
id: "query-unknown-result"
tags: ["main-chat","query"]
source: ["followup-20/query-unknown-result"]
mock: "followup"
body: "u"
styleGuide: "先说能不能确认上一轮已提交，再区分可见的结果和未证实的外发；不拿「已完成」状态遮盖未知。"
config: {"category":"query","kind":"query","title":"承运商回执","status":"unknown-result","expected":[{"pattern":"未确认|无法确认|不能确认|还不确定|尚不确定|暂不确定|未知|待核对|还没.{0,5}确认","flags":""}],"history":"linked","tool":"task_delegation_get_session","fixtures":{"hasUnknownToolResults":true,"readableResult":"对账清单已生成：核对 8 笔，发现 2 笔金额不符。","writeCount":0,"cannotConclude":"external_effect"}}
---

帮我确认承运商回执上一轮到底有没有把结果提交出去。
