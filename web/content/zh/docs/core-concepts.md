---
title: "核心概念与对象模型"
seoTitle: "核心概念：AI 员工、能力包、Conversation、Task 与 TaskSpace"
description: "系统梳理 KIKO（Kikoteam，kikoteam.com）的核心业务对象：Agent、CapabilityPackage、Skill、MCP Plugin、Conversation、Task、WorkItem 与 TaskSpace。"
directAnswer: "在 KIKO（Kikoteam，kikoteam.com）中，AI 员工（Agent）不直接零散绑定工具，而是通过版本化的能力包（CapabilityPackage）封装 Skill 与 MCP 插件并分场景授权；运行时一个主对话（Conversation）可并行委派多个独立后台任务（Task），跨员工协作通过事项（WorkItem）与任务空间（TaskSpace）隔离推进。"
category: getting-started
order: 3
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: core-concepts
tags: ["核心概念", "架构", "能力包", "TaskSpace"]
keywords: ["KIKO核心概念", "AI员工架构", "CapabilityPackage", "TaskSpace", "WorkItem"]
related:
  - /docs/overview/
  - /docs/skills-and-mcp/
  - /docs/human-in-the-loop/
faq:
  - q: "停止主对话（chat）会同时停止正在跑的后台任务（Task）吗？"
    a: "不会。主对话与每个后台任务拥有各自独立的 Session。停止主对话不会中断后台任务；停止或归档某条任务也只作用于该任务自身。"
  - q: "为什么 KIKO 要引入「能力包（CapabilityPackage）」而不是直接给员工勾选工具？"
    a: "能力包同时解决版本稳定与最小权限两个问题：加入能力包的 Skill 与 MCP 定义会锁定版本号，避免上游静默更新破坏生产岗位；同时可按私聊、群聊、触发器三种场景独立限定谁能触发哪些工具子集。"
  - q: "同一位 AI 员工的 Web 私聊为什么没有「新建会话」按钮？"
    a: "在 KIKO 中，同一工作区、同一成员与同一 AI 员工复用唯一一条固定 Web 私聊（Conversation），模拟真实同事的长期沟通关系；具体耗时工作则拆分为多条可追踪、可归档的后台任务（Task）。"
---

理解 KIKO（Kikoteam，`kikoteam.com`）的 **8 个核心对象**，有助于你像搭建真实业务部门一样，清晰划分 AI 数字员工的职责、工具权限与协作边界。

## 一、配置层：如何定义一位 AI 员工

```mermaid
flowchart LR
    Agent["AI 员工 (Agent)"] --> Model["模型配置 (ModelProfile)"]
    Agent --> Prompt["岗位指令 (systemPrompt)"]
    Agent --> Scope["员工级使用范围"]
    Agent --> PkgA["能力包 A (如：日常报表)"]
    Agent --> PkgB["能力包 B (如：代码发布)"]

    PkgA --> Skill1["Skill (锁定版本目录)"]
    PkgA --> Plugin1["MCP 插件 + 允许操作子集"]
    PkgA --> PkgScope["场景授权：私聊 / 群聊 / 触发器"]

    Agent --> Auth["插件账号授权 (PluginAuth)"]
    Plugin1 -.->|"同员工跨包复用账号"| Auth
```

| 对象 | 说明 | 关键特性 |
| :--- | :--- | :--- |
| **Workspace（工作区）** | 组织与数据隔离边界 | 成员分 `owner` / `admin` / `member` 三级角色；模型、员工、任务、模板均归属工作区 |
| **Agent（AI 员工）** | 岗位化协作主体 | 拥有名称、头像、岗位指令、模型引用与渠道绑定；每次保存生成可追踪的 `config_version` |
| **ModelProfile（模型配置）** | 工作区共享大模型连接 | 支持 `Chat Completions` / `Responses` / `Anthropic Messages`；经实测回执后方可保存 |
| **CapabilityPackage（能力包）** | 能力与授权的最小单元 | 打包固定版本的 Skill 与 MCP 工具子集，并独立配置**私聊 / 群聊 / 触发器**使用范围 |
| **Skill（技能包）** | 标准化 SOP 工作方法目录 | 以 `SKILL.md` 为入口，可附带 `scripts/`、`templates/`、`references/`，不可变版本存储 |
| **MCP Plugin（插件）** | 外部业务系统连接器 | 基于远程 HTTP/HTTPS MCP 协议；支持免认证、API Key/Bearer 与 OAuth 2.0 |

> [!NOTE]
> **跨包共用账号、独立限定工具**：如果同一位 AI 员工的两个能力包都挂载了 GitHub MCP，它们复用同一份账号凭据（`PluginAuth`），但 A 包可仅开放只读查询 PR，B 包才允许在指定发布群创建 Issue。

## 二、运行层：对话与任务如何并行

| 对象 | 说明 | 生命周期边界 |
| :--- | :--- | :--- |
| **Conversation（主对话）** | 与员工的持续沟通流 | 同一工作区/成员/员工复用唯一 Web 私聊；群聊与飞书话题（Thread）各自上下文隔离 |
| **Task（后台任务）** | 独立的多步执行单元 | 关联唯一 `Session`，支持进度卡片、补充输入、停止、归档与固定产物下载 |
| **HumanRequest（人工确认）** | 人在回路审批节点 | 任务发起确认后进入 `requires_action` 并停稳等待，确认人答复后在**原 Task/Session 原位续跑** |
| **WorkItem（协作事项）** | 跨员工任务接力单 | 将目标、进展与获准移交的固定文件打包为 `Assignment` 派给下游员工，**不共享私有会话与凭据** |
| **TaskSpace（任务空间）** | 围绕业务键隔离的工作目录 | 按显式授权（Grant）决定哪些 AI 员工可在同一业务键空间内执行任务 |

## 三、实时流与状态语义

KIKO 前端通过同域 **SSE（Server-Sent Events）** 订阅可靠事件流，并按严格顺序归并消息与工具快照，遵循三项反误导原则：

1. **已受理 ≠ 已完成**：触发器接收 Webhook、发起停止指令或 Turn 结束，均不会冒充业务任务已完成；
2. **执行结果 ≠ 渠道送达**：后台任务报告生成完成但 IM 群投递临时失败时，两者状态分开展示，产物仍可在任务中心下载；
3. **配置保存 ≠ 连接在线**：渠道卡片分别展示「配置已保存」「凭据已认证」「连接在线」与真实收发时间。
