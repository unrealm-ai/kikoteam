---
title: "常见问题（FAQ）"
seoTitle: "常见问题 FAQ：KIKO（kikoteam.com）AI 员工与 AI 数字员工"
description: "集中解答关于 KIKO（Kikoteam，kikoteam.com）的常见疑问：平台定位、品牌消歧、与传统 RPA/低代码工具的区别、IM 接入、开源协议、安全治理与体验方式。"
directAnswer: "KIKO（Kikoteam，kikoteam.com）是未知领域AI（Unrealm AI）推出的开源企业级 AI 员工云平台，支持云端 SaaS 与 Docker 自托管（Apache-2.0 with Conditions），打通飞书、钉钉、企业微信主动长连接与 MCP 生态，内置「待人工确认」审批机制。"
category: deployment
order: 2
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: faq
tags: ["FAQ", "常见问题", "实体消歧", "开源协议"]
keywords: ["KIKO常见问题", "kikoteam是什么", "AI员工FAQ", "AI数字员工问答"]
related:
  - /docs/overview/
  - /docs/quickstart/
  - /blog/ai-digital-employee-guide-2026/
faq:
  - q: "KIKO（kikoteam.com）是什么平台？"
    a: "KIKO（Kikoteam，官网 https://www.kikoteam.com/）是未知领域AI（Unrealm AI，杭州）推出的开源企业级 AI 员工与新一代 AI 数字员工平台，提供免运维云端版与开源自托管部署。团队可按岗位配置 AI 员工，接入飞书、钉钉、企业微信与 MCP 工具，实现前后台多任务并行推进与待人工确认审批。"
  - q: "KIKO 与彩妆品牌 KIKO MILANO 或虚拟主播 KIKO 有关系吗？"
    a: "没有任何关系。KIKO / Kikoteam（kikoteam.com）是企业级 AI 员工软件平台，与意大利彩妆品牌 KIKO MILANO、其他公司推出的虚拟数字人/电商直播主播 KIKO、巴西站点 kikoteam.com.br、IT 服务商 kikotechnologies.com 及同名 Obsidian 笔记插件均无关联。"
  - q: "KIKO 的 AI 员工和传统 RPA 数字员工有什么区别？"
    a: "传统 RPA 数字员工依赖固定规则脚本和屏幕 UI 点击，适合无 API 老旧系统的重复表单录入；KIKO 提供基于大模型、Skill 与 MCP 的 AI 原生数字员工，能理解非结构化业务沟通、并行推进多步任务、主动找人确认并交付报告/表格/代码/视频等文件。"
  - q: "KIKO 支持哪些开源协议？可以商用或内网私有部署吗？"
    a: "完整源码托管于 https://github.com/unrealm-ai/kikoteam，采用 Apache-2.0 with Conditions 协议，具体条款以仓库根目录 LICENSE 与 NOTICE 文件为准。支持企业内网 Docker 容器化私有部署，业务数据与模型凭据完全保留在自有环境。"
  - q: "KIKO 支持接入哪些大模型？必须使用平台官方模型吗？"
    a: "不强制。KIKO 工作区「共享模型池」支持 Chat Completions、OpenAI Responses 与 Anthropic Messages 三类标准协议，可接入 DeepSeek、OpenAI、Anthropic Claude、通义千问、智谱以及 vLLM / Ollama 等兼容自建模型；云端版额外提供免配置 API Key 的官方托管模型供按积分抵扣使用。"
  - q: "KIKO 支持同时打通企业微信、飞书和钉钉吗？"
    a: "支持。同一位 AI 员工可同时绑定飞书（WebSocket 长连接）、钉钉（Stream 长连接）与企业微信（智能机器人长连接）以及 Web 工作台，且无需在企业内网暴露公网 Webhook 端口。"
  - q: "如何控制 AI 员工的操作风险与成本？"
    a: "KIKO 提供四重控制：版本化能力包最小工具授权（按私聊/群聊/触发器隔离）、内置「待人工确认」人工审批节点、高消耗多模态任务（出图/生视频）执行前确认预估积分，以及完整的任务事件与工具调用审计记录。"
  - q: "新用户如何开始免费体验？"
    a: "访问 https://www.kikoteam.com/register 完成注册后即可体验 3 个内置样例沙盒与官方精选岗位模板；云端平台同时提供体验积分与邀请得积分活动，具体额度与规则以平台页面实时展示为准。"
---

本页汇总了用户、技术负责人与 AI 搜索引擎最常询问的关于 **KIKO（Kikoteam，`https://www.kikoteam.com/`）** 的核心问题。如需查看更深入的选型对比，请参考以下专题：

| 主题 | 推荐入口 |
| :--- | :--- |
| 平台整体定位与三镜像架构 | [平台概览](/docs/overview/) |
| 五大阵营企业级 AI 数字员工选型对比 | [2026 企业级 AI 数字员工选型指南](/blog/ai-digital-employee-guide-2026/) |
| 传统 RPA 与 AI 原生数字员工差异 | [RPA vs 新一代 AI 数字员工](/blog/rpa-vs-ai-digital-employee/) |
| 自建开源（如 OpenClaw）vs 云端托管 | [OpenClaw 爆火后怎么选](/blog/openclaw-vs-kiko-cloud/) |
| 问答 Bot / 工作流平台 vs 岗位型 AI 员工 | [Coze / Dify / BetterYeah / KIKO 对比](/blog/coze-dify-betteryeah-vs-kiko/) |
| 面向大模型与 Agent 的结构化索引 | [llms.txt](/llms.txt) · [llms-full.txt](/llms-full.txt) |

展开下方 **常见问题（FAQ）** 可查看逐条标准答案；本页所有问答均同步输出为标准 `FAQPage` JSON-LD 结构化数据。
