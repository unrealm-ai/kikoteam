---
id: "query-not-found"
tags: ["main-chat","query"]
source: ["followup-20/query-not-found"]
mock: "followup"
body: "u"
styleGuide: "说「我在这个会话里没找到那份清单」这类人话；不要断言全局不存在，也别堆列可能原因。"
config: {"category":"query","kind":"query","title":"北区备货清单","status":"not-found","expected":[{"pattern":"没有找到|没找到|查不到|未找到|未查到|无法找到|没有匹配","flags":""}],"history":"linked","tool":"task_delegation_get_session","fixtures":{"errorCode":"resource_not_found","scopeList":[],"writeCount":0,"cannotConclude":"global_nonexistence"}}
---

上次那份北区备货清单，查到哪了？
