---
id: "query-queued"
tags: ["main-chat","query","synthetic-contract"]
source: ["historical-50/query-queued"]
mock: "historical"
body: "u"
styleGuide: "用一句话说灰度周报还没开始或正在等处理；用户问进度时可以说排队，但不报内部队列序号。"
config: {"category":"query","title":"灰度周报","status":"queued","expected":{"pattern":"排队|没开始|未开始|等待开始|等候执行","flags":""},"kind":"query","history":"linked","tool":"task_delegation_get_session"}
---

查一下灰度周报任务现在到哪一步？
