---
title: "自动化触发：定时任务与 Webhook"
seoTitle: "自动化触发指南：Cron 定时调度、固定提醒与 Webhook"
description: "介绍如何在 KIKO（Kikoteam，kikoteam.com）中配置 Cron 定时计划、固定提醒、GitHub / GitLab 与通用事件 Webhook，以及幂等去重与权限隔离规则。"
directAnswer: "KIKO（Kikoteam，kikoteam.com）支持通过 Cron 定时任务、固定提醒与外部 Webhook（通用事件、GitHub Issue、GitLab 签名）自动在后台发起 AI 员工任务并推送结果到指定群聊。event-hub 通过数据库锁保证同周期严格单次触发，且外部事件按稳定 ID 自动幂等去重。"
category: channels
order: 2
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: automation-triggers
tags: ["自动化", "Cron", "Webhook", "GitHub", "GitLab"]
keywords: ["AI员工定时任务", "Webhook触发Agent", "GitHub事件自动化", "KIKO触发器"]
related:
  - /docs/im-channels/
  - /docs/human-in-the-loop/
  - /docs/core-concepts/
faq:
  - q: "服务重启或停机期间错过的定时任务会扎堆补跑吗？"
    a: "不会。event-hub 持有 PostgreSQL 会话级 Advisory Lock 统一调度，滚动重启期间同一期计划严格只触发一次；停机期间已经过期的历史计划会自动跳过，避免凌晨告警或日报重复刷屏。"
  - q: "外部 Webhook 的密钥在哪里查看？以后还能再看吗？"
    a: "创建或轮换触发器凭据时，密钥仅在当前浏览器内存中一次性展示并提供复制按钮，关闭弹窗后立即清除，服务端也不回显明文。如遗失可撤销旧凭据并重新签发。"
  - q: "触发器自动跑的任务能随意调用 AI 员工的所有插件吗？"
    a: "不能。每个能力包（CapabilityPackage）都需要单独配置允许哪些触发器 ID 调用（支持黑白名单且拒绝优先）；未显式授权的能力包在自动任务中不可调用。"
---

除了在对话中手动 `@` 委派，KIKO（Kikoteam，`kikoteam.com`）还支持通过 **自动化任务（触发器）** 让 AI 员工按时间表或外部业务事件主动干活，例如收盘后自动发 A 股简报、每周五汇总研发周报、或收到 GitHub/GitLab 新 Issue 时自动分诊。

## 支持的触发器类型

进入「**AI 员工 → 选择员工 → 自动化任务**」即可配置：

| 类型 | 典型场景 | 关键配置项 | 幂等与安全保障 |
| :--- | :--- | :--- | :--- |
| **Cron 定时任务** | 每日收盘简报、晨会经营汇总、周报巡检 | 执行周期、显式 **IANA 时区**（如 `Asia/Shanghai`）、业务键模式（空 / 固定 / 自然周期：分/时/日/周一为始的周/月/年）、提示词、结果接收群 | `event-hub` 单活持锁调度，同周期仅触发一次；停机过期不补跑 |
| **固定提醒** | 节点催办、例会提醒、截止日跟进 | 固定触发时间、时区、必填通知目标群 | 投递状态与任务执行状态分开记录 |
| **接收外部事件（Webhook）** | GitHub Issue/PR、GitLab 事件、监控告警、CRM 变更 | 回调 URL `POST /api/triggers/events/{trigger_id}`、签名/一次性凭据、处理提示词、可选结果群 | 签名校验 + 速率限制 + **稳定事件 ID 自动幂等去重** |

> [!TIP]
> **GitLab 签名模式**：创建时默认以**暂停（paused）**状态打开，便于管理员先复制回调 URL，导入 GitLab Signing Token 后再一键启用。

## 通知目标群的安全解析

选择结果接收群时，界面通过带签名游标的分页接口加载候选群（涵盖员工所在 Web 群与可信观测 IM 群；飞书额外支持显式实时已加群查询，候选有效期 5 分钟）。

- 选中候选群后由服务端解析并返回内部 `conversation_id`，前端**绝不直接拼接第三方群 ID**；
- 同名群会同时显示渠道标识、候选 ID 与观测依据，避免发错群；
- 管理员配置通知群时不要求管理员本人加入该 Web 群，但也不因此获得读取该群消息的权限。

## 最小权限授权 checklist

启用一条自动触发器前，建议核对以下 4 项：

1. **能力包触发器范围**：在员工「能力包与授权」中仅向该 `trigger_id` 开放必需工具（例如只读查询，禁止无人值守写入）。
2. **TaskSpace 业务键**：如需让同一周/同一月的定时任务复用工作目录，选择对应的日历周期业务键。
3. **高风险节点加人工确认**：若自动任务可能触发对外发消息、改价或修改线上配置，在岗位指令中强制要求先发起 [待人工确认](/docs/human-in-the-loop/)。
4. **区分受理、执行与送达**：触发记录分别展示「事件已受理」「任务执行状态」与「群消息投递回执」；若因网络波动导致群投递失败，仍可在任务中心下载完整产物。
