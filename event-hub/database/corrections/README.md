# 上线前数据订正

## 迁移 135：清理旧事项和无卡确认

数据库迁移 `000135_legacy_work_cleanup.sql` 自动清理旧事项及其分派、交接边界、事项进展和文件交接记录，以及 `card_task_id IS NULL` 的人工确认和相关投递记录。不删除普通后台任务、任务卡、绑定任务卡的确认、正常聊天消息或已结束轮次。旧事项的专用执行会话会归档，其遗留输入及旧确认的待执行继续输入会取消，不会转成新任务。已经发到外部渠道的历史消息无法撤回。

发布时先停旧版 Backend／Engine、渠道入站和通知投递，确认在途执行和旧通知均已停稳。备份数据库并验证可恢复，再启动 Event Hub 执行迁移；迁移成功后启动新版服务，旧版服务不得恢复写入。若旧工作仍在运行、通知仍在发送或回执结果不明，或发现新卡与待清理数据有交集，迁移会整体回滚。查明这些记录后再重试，不要用删除代替核对。此迁移不可逆，需恢复时使用已核验的数据库备份。

可在维护窗口、备份后用只读 SQL 核对目标和数量：

```sql
SELECT count(*) AS legacy_work_items FROM manager_work_items;
SELECT count(*) AS legacy_confirmations FROM manager_human_requests WHERE card_task_id IS NULL;
SELECT count(*) AS card_confirmations_preserved FROM manager_human_requests WHERE card_task_id IS NOT NULL;
```

迁移后前两项应为零，新卡确认数量应与迁移前一致。实测旧卡回调不续跑、新卡正常发起和答复后再恢复入口。普通历史后台任务不出现在仅显示任务卡的列表中；这次清理不会主动取消普通任务。

[旧版人工订正脚本](remove-legacy-human-confirmations.sql)只单独处理无卡确认，原用于仅部署到迁移 133 的环境。新版本由迁移 135 统一清理，不需要额外执行该脚本。
