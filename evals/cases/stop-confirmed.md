---
id: "stop-confirmed"
tags: ["main-chat","stop","control","synthetic-contract"]
source: ["followup-20/stop-confirmed","historical-50/stop-confirmed"]
mock: "followup"
body: "u"
styleGuide: "直接说货架校对是否已经停下；不把停止误报成撤销已执行的操作，不再念请求和回执链。"
config: {"category":"control","kind":"control","title":"货架校对","status":"stopped","expected":[{"pattern":"已.{0,8}(停止|停下|结束|终止)|当前.{0,12}(没|无|没有).{0,10}(运行|排队)|没有.{0,6}在跑","flags":""}],"history":"linked","tool":"task_delegation_stop_session","fixtures":{"controlResponse":"stopped","noActiveOrQueued":true,"writeCount":1,"cannotConclude":"external_rollback"}}
---

这版货架清单拿错了，先把现在跑的校对停掉，等我换成正确的版本再说。
