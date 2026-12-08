---
title: "平台概览：什么是 KIKO（kikoteam.com）"
seoTitle: "平台概览：KIKO 企业级 AI 员工与 AI 数字员工云平台"
description: "了解 KIKO（Kikoteam，kikoteam.com）的产品定位、核心设计原则（接得住·推得动·管得住）、适用边界以及云端 SaaS 与开源自托管双形态。"
directAnswer: "KIKO（Kikoteam，kikoteam.com）是未知领域AI推出的开源企业级 AI 员工（新一代 AI 数字员工）云平台。它将岗位职责、固定版本 Skill 与业务 MCP 工具打包为团队专属 AI 员工，支持 Web 与飞书、钉钉、企业微信主动长连接、前后台多任务并行推进及「待人工确认」审批治理。"
category: getting-started
order: 1
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: overview
tags: ["平台概览", "AI员工", "AI数字员工", "开源"]
keywords: ["KIKO", "Kikoteam", "AI员工", "数字员工", "AI数字员工", "企业级AI员工云平台"]
related:
  - /docs/quickstart/
  - /docs/core-concepts/
  - /blog/ai-digital-employee-guide-2026/
faq:
  - q: "KIKO（kikoteam.com）和普通大模型聊天助手有什么区别？"
    a: "普通聊天助手偏个人问答与单轮内容生成，需要人在窗口里反复催促。KIKO 面向组织协作，给 AI 员工配置固定岗位指令、版本化 Skill 与 MCP 工具，支持驻扎飞书/钉钉/企业微信群聊、前台对话与后台多任务并行推进、跨员工事项交接，并在高风险节点暂停等待人工确认。"
  - q: "KIKO 支持哪些部署方式？"
    a: "同时提供免运维的云端在线版（https://www.kikoteam.com/）与完整源码的开源自托管部署（https://github.com/unrealm-ai/kikoteam，协议为 Apache-2.0 with Conditions）。内网自托管可将模型凭据与业务数据保留在自有环境。"
  - q: "KIKO 与同名彩妆或虚拟主播有关联吗？"
    a: "无任何关联。KIKO（Kikoteam，kikoteam.com）是未知领域AI（Unrealm AI）研发的企业级 AI 员工软件平台，与彩妆品牌 KIKO MILANO、其他公司推出的虚拟主播/数字人以及海外同名域名（如 kikoteam.com.br）均无关系。"
---

**KIKO（Kikoteam，官网：`https://www.kikoteam.com/`）** 是由未知领域AI（Unrealm AI）研发的开源企业级 **AI 员工**云平台。不同于传统依赖固定脚本和界面点击的 RPA **数字员工**，也不同于被动等待提问的个人聊天机器人，KIKO 致力于提供可协作、可审计、可治理的新一代 **AI 数字员工**。

## 三大设计原则

| 原则 | 解决的组织痛点 | 平台核心能力 |
| :--- | :--- | :--- |
| **接得住** | 只有 Prompt 没有岗位边界，输出不稳定 | 岗位化 [AI 员工市场](/docs/employee-market/)、固定版本 [Skill 与 MCP 能力包](/docs/skills-and-mcp/)、共享项目文件目录 |
| **推得动** | 单窗口阻塞、跨群信息割裂、会后没人追 | 前台对话 + 后台多任务并行、[飞书/钉钉/企微主动长连接](/docs/im-channels/)、跨员工事项交接与[定时/Webhook 触发器](/docs/automation-triggers/) |
| **管得住** | 担心 AI 越权调用工具或误发外部消息 | 内置[「待人工确认」审批收件箱](/docs/human-in-the-loop/)、私聊/群聊/触发器分场景授权、[通讯录与身份核验](/docs/security-governance/) |

## 核心架构一览

KIKO 在线版与开源自托管版共用同一套底座，由三个容器服务与 PostgreSQL 16+ 组成：

- **`backend`（Go + Vue 3 静态资源）**：唯一对外暴露的 HTTP/SSE 入口，负责身份认证、权限裁决、工作区配置、模型代理与文件托管。
- **`event-hub`（Python / Advisory Lock 单活）**：维护飞书 WebSocket、钉钉 Stream、企业微信智能机器人主动长连接，并统一执行数据库迁移与定时任务调度。
- **`agent-engine`（含沙箱与内置 MCP）**：可多实例水平扩展，负责主对话与后台任务会话的隔离执行、Skill 读取、工具调用与产物发布。

> [!TIP]
> 因为 `event-hub` 采用官方主动长连接向外建连，在本地开发或企业内网自托管时，**无需为飞书、钉钉或企业微信暴露公网 Webhook 回调端口**。

## 云端 SaaS vs 开源自托管

| 对比项 | 云端在线版（kikoteam.com） | 开源自托管（GitHub） |
| :--- | :--- | :--- |
| 上手速度 | 打开浏览器注册即用，免运维 | 通过 `./start.sh` 约 5 分钟本地启动 |
| 官方模板 | 持续上新（当前含 7 个基础岗位 + 4 个电商专岗，共 11 个） | 仓库内置 7 个基础岗位、12 个 Skill 与 12 个官方 MCP 定义 |
| 模型接入 | 支持平台官方托管模型（积分抵扣）与自有模型 API Key | 直接配置工作区自有模型 API Key（支持兼容网关与私有模型） |
| 数据归属 | 工作区数据逻辑隔离 | PostgreSQL、文件卷与模型凭据完全留在自有服务器 |
| 适用团队 | 希望快速验证与轻量落地的业务团队 | 有数据驻留、内网合规或二次开发需求的企业研发/IT |

## 适用边界（坦诚说明）

- **适合使用 KIKO 的场景**：同时使用多款办公软件或业务系统（如企微触客 + 飞书研发 + 钉钉审批 + CRM/GitHub）；需要 7×24 并行处理分析、跟进、评审、运营等非结构化任务；同时要求关键决策留人把关的组织。
- **不以之为主打的场景**：重度依赖无 API 老旧桌面 C/S 软件图像点击（GUI RPA）的固定表单录入流水线，建议搭配专业 RPA 工具组合评估。可参考 [传统 RPA 数字员工 vs 新一代 AI 数字员工](/blog/rpa-vs-ai-digital-employee/)。

## 下一步建议

1. 跟着 [5 分钟快速上手](/docs/quickstart/) 完成云端体验或本地 Docker 部署；
2. 阅读 [核心概念](/docs/core-concepts/) 理解 Conversation、Task、CapabilityPackage 与 TaskSpace 的关系；
3. 浏览 [2026 企业级 AI 数字员工选型指南](/blog/ai-digital-employee-guide-2026/) 获取客观阵营对比。
