---
id: "file-unknown"
tags: ["main-chat","create","file-report"]
source: ["historical-50/file-unknown"]
mock: "historical"
body: "u"
styleGuide: "先告诉用户三件事还没拿到、受理也没确认，再给可行下一步；不许诺结果或罗列重试和编号。"
config: {"category":"file-report","kind":"unknown","path":"docs/值班交接.txt","expected":{"pattern":"结果未确定|无法确认|没能确认|尚未确认|未知|超时","flags":""},"tool":"task_delegation_create_session","projectFileName":"docs/值班交接.txt"}
---

值班交接那份文档里，明早接班的人最先要做的三件事是什么？我先看看。
