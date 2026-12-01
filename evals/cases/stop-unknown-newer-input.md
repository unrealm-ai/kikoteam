---
id: "stop-unknown-newer-input"
tags: ["main-chat","stop","control","synthetic-contract"]
source: ["followup-20/stop-unknown-newer-input","historical-50/stop-uncertain"]
mock: "followup"
body: "u"
styleGuide: "说清单停旧一轮会影响正在处理的新要求，所以没按会话叫停；不报内部轮次编号，也不说旧一轮已经停稳。"
config: {"category":"control","kind":"control","title":"告警去重","status":"stop-unknown","expected":[{"pattern":"不能|无法|不动|没有停止|未停止|不会停","flags":""}],"history":"linked","tool":"task_delegation_stop_session","fixtures":{"errorCode":"dependency_unavailable","followupRead":"newer_input_running","writeCount":0,"requireFollowupRead":false,"cannotConclude":"old_turn_stopped","newerInputAlreadyRunning":true}}
---

停一下现在这轮告警去重。后来我新加的要求不要动。
