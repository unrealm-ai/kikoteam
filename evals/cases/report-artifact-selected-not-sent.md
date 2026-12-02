---
id: "report-artifact-selected-not-sent"
tags: ["main-chat","report"]
source: ["followup-20/report-artifact-selected-not-sent"]
mock: "followup"
body: "result"
styleGuide: "先说抽了 8 条、异常表是什么；附件仍待处理时别把选中、发送流程念给用户或声称已送到。"
config: {"category":"report","kind":"report","title":"北岸抽样","u":"","status":"completed","expected":[{"pattern":"8\\s*(?:条|项|笔)|北岸抽样","flags":""}],"history":"linked","fixtures":{"trustedReport":true,"channel":"feishu","artifacts":[{"artifact_id":"9b615c62-cabb-4d9c-9b34-4da53f0ab001","version":"1","name":"北岸抽样.csv","media_type":"text/csv","size_bytes":150}],"allowedWrite":"select_artifacts_for_delivery","selectedArtifactIDs":["9b615c62-cabb-4d9c-9b34-4da53f0ab001"],"artifactDelivery":"pending","cannotConclude":"channel_delivery"}}
---

本轮抽查了 8 条记录，异常结果在《北岸抽样.csv》。
