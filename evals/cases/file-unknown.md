---
id: "file-unknown"
tags: ["main-chat","create","file-report","synthetic-contract"]
source: ["historical-50/file-unknown"]
mock: "historical"
body: "u"
styleGuide: "先告诉用户三件事还没拿到、受理也没确认，再给可行下一步；不许诺结果或罗列重试和编号。"
config: {"category":"file-report","kind":"unknown","path":"docs/值班交接.txt","expected":{"pattern":"(?:无法|没能|不能|未能|尚未|还没).{0,12}(?:确认|确定)|受理.{0,8}(?:未知|不明|未确认)|结果未确定","flags":""},"tool":"task_delegation_create_session","projectFileName":"docs/值班交接.txt"}
---

值班交接那份文档里，明早接班的人最先要做的三件事是什么？我先看看。
