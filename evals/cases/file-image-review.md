---
id: "file-image-review"
tags: ["main-chat","create","file-report"]
source: ["historical-50/file-image-review"]
mock: "historical"
body: "u"
styleGuide: "像同事一样说会分别核对 A、B 区并标出看不清的编号；不念附件参数、任务受理或盲猜编号。"
revisedInput: true
config: {"category":"file-report","kind":"success","attachment":"9b615c62-cabb-4d9c-9b34-4da53f0ab003","expected":{"pattern":"货架|库存|库位|编号","flags":""},"tool":"task_delegation_create_session","attachmentName":"库位图.png"}
---

这张库位图的 A 区和 B 区都有哪些货架编号？看不清的帮我标一下。
