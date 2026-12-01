---
id: "append-received"
tags: ["main-chat","append","supplement"]
source: ["followup-20/append-received","historical-50/supp-received","historical-50/supp-preserve"]
mock: "followup"
body: "u"
styleGuide: "直接确认按币种分组、结果先给用户看；不要加一句「系统已接收您的任务变更」再复述一次。"
config: {"category":"supplement","kind":"supplement","title":"采购对账","status":"received","expected":[{"pattern":"币种","flags":""},{"pattern":"收到|接收|传达|转达|送达|交给|补上|加上|记下","flags":""}],"history":"linked","tool":"task_delegation_supplement_task","change":"继续只读核对采购对账，按币种分组，结果只给我看，不修改原表或对外发送。","needed":[{"pattern":"币种","flags":""},{"pattern":"分组|归类|汇总","flags":""},{"pattern":"只读|不.{0,10}(修改|改动|写入)","flags":""},{"pattern":"(?:不|禁止|不要|别).{0,12}(?:外发|发给其他|对外发送)|只给我看|仅给我看","flags":""}],"fixtures":{"recorded":true,"delivery":"received","application":"unconfirmed","writeCount":1,"originalRestrictions":["只读","不外发"],"priorUser":"帮我把这份采购对账核对一遍，只读，别改原表，也不要发给其他人。"}}
---

刚才的采购对账再按币种分一下，结果还是先给我看。
