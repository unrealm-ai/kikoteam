---
id: "query-blocked"
tags: ["main-chat","query"]
source: ["historical-50/query-blocked"]
mock: "historical"
body: "u"
styleGuide: "直接告诉用户发票抽查卡在何处；不知道原因就说明查不到具体卡点，不念状态码或泛泛说系统受阻。"
config: {"category":"query","title":"发票抽查","status":"blocked","expected":{"pattern":"(权限|访问|授权).{0,15}(拒绝|不足|缺失|没有|阻塞)|受阻|阻塞","flags":""},"kind":"query","history":"linked","tool":"task_delegation_get_session","reason":"source_access_denied"}
---

看一下发票抽查卡在哪里了。
