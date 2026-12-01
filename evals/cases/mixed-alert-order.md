---
id: "mixed-alert-order"
tags: ["main-chat","append","supplement","create","mixed","file"]
source: ["local-delegation/mixed-alert-order"]
mock: "mixed"
body: "u"
styleGuide: "先说告警会继续查并补核发布记录，再说订单只查物流，顺手带上不回滚、不退款；不报新建任务、后台交接或无关文件路径。"
config: {"kind":"mixed","category":"mixed-delegation","title":"INC-207 支付告警日志","fixtures":{"writeCount":2},"expected":[{"pattern":"告警|INC-207","flags":""},{"pattern":"订单|ORD-1042","flags":""}]}
---

继续查那个支付告警，这次也核对发布记录，还是只读，不要回滚。另外查订单 ORD-1042 的物流，不要退款。告警发布记录在 uploads/incident-release.txt，订单物流在 uploads/order-logistics.txt。
