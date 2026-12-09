---
title: "能力包、Skill 与 MCP 插件指南"
seoTitle: "Skill 技能库与 MCP 插件接入指南（12 官方 Skill + 12 MCP）"
description: "详解 KIKO（Kikoteam，kikoteam.com）的 12 个内置官方 Skill、12 个官方 MCP 插件（含微信公众号、飞书云文档、钉钉待办、纷享销客 CRM、GitHub）、导入方式与自定义远程 HTTPS MCP 接入。"
directAnswer: "KIKO（Kikoteam，kikoteam.com）开箱内置 12 个官方 Skill 工作方法包与 12 个官方 MCP 插件，并支持通过 ZIP、公开 GitHub 仓库或 Markdown 导入自定义 Skill，以及挂载任意远程 HTTPS MCP Server（支持免认证、API Key/Bearer 与 OAuth 2.0）。所有资源均通过能力包锁定版本后分配给 AI 员工。"
category: capabilities
order: 1
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: skills-and-mcp
tags: ["MCP", "Skill", "能力包", "飞书MCP", "纷享销客", "GitHub"]
keywords: ["MCP插件", "飞书MCP", "钉钉MCP", "纷享销客CRM MCP", "Skill技能包", "KIKO插件"]
related:
  - /docs/core-concepts/
  - /docs/employee-market/
  - /docs/security-governance/
faq:
  - q: "KIKO 支持企业自己写的内部 MCP Server 吗？"
    a: "支持。在「资源库 → 插件」点击「+ 新增插件」，填入远程 HTTP/HTTPS MCP 端点与认证方式即可。自托管环境如需访问内网私网网段 MCP，需通过 KIKO_MCP_PRIVATE_CIDRS 显式配置白名单；环回与链路本地地址默认永不允许。"
  - q: "更新 Skill 后，正在运行的任务会突然改变行为吗？"
    a: "不会。每次发布 Skill 都会生成不可变版本目录。已绑定的能力包会锁定当时版本号，历史与进行中的会话沿用创建时的版本快照；新版本需由搭建者显式点击升级并保存后才对新任务生效。"
  - q: "MCP 插件的账号凭据可以全工作区共享，还是按员工隔离？"
    a: "两种都支持。KIKO 支持「工作区共享连接」与「员工专属账号」两种模式；凭据经真实 initialize / tools/list 探测通过后加密入库，保存后绝不回显明文。"
---

在 KIKO（Kikoteam，`kikoteam.com`）中，**Skill（技能）** 定义“按什么标准与脚本做事”，**MCP 插件（Plugin）** 提供“能连哪些外部系统”，而 **能力包（CapabilityPackage）** 负责把两者锁定版本并按场景授权给 AI 员工。

## 一、12 个内置官方 Skill 技能包

Skill 是以顶层 `SKILL.md` 为入口的标准目录，可包含 `scripts/`（Python / Bash 等）、`templates/` 与 `references/`：

| 标识 | 官方名称 | 分类方向 | 典型交付与用途 |
| :--- | :--- | :--- | :--- |
| `status-report` | 项目周报与风险汇总 | 办公协作 | 按进展、风险、阻塞项与下周计划生成结构化周报 |
| `minimax-xlsx` | Excel 合并与公式校验 | 行情与数据 | 多表合并、字段对齐、公式校验与经营报表生成 |
| `reconciliation` | 账表对账 | 行情与数据 | 核对两份流水或台账差异，输出差异明细与汇总表 |
| `market-close` | A 股收盘简报 | 行情与数据 | 结合指数与个股真实行情数据生成带时间戳的复盘简报 |
| `synthesize-research` | 用户反馈归纳 | 信息研究 | 从访谈、工单或评论中提炼高频痛点与需求聚类 |
| `competitive-brief` | 竞品与行业简报 | 信息研究 | 对比产品定位、功能变化与公开市场动态 |
| `tavily-search` | Tavily 资讯检索与核实 | 信息研究 | 多源检索公开资讯并交叉核实来源 |
| `kb-article` | 客服 FAQ 整理 | 销售服务 | 将零散问答或排障记录沉淀为标准知识库文章 |
| `draft-content` | 多渠道内容初稿 | 内容运营 | 基于素材撰写公众号、社区、企微或邮件初稿 |
| `pptx-generator` | 汇报 PPT 制作 | 内容运营 | 生成结构化、可编辑的演示文稿文件 |
| `video-editing` | 视频剪辑与素材合成 | 内容运营 | 剪切、拼接上传视频/图片与配乐（单文件上限 32 MiB），输出可下载 MP4 |
| `code-review` | GitHub PR 评审 | 工程研发 | 结合代码变更检查边界条件、潜在缺陷与规范符合度 |

### 导入自定义 Skill 的 4 种方式

在「**资源库 → 技能**」支持：

1. **ZIP 压缩包上传**：保留 `SKILL.md` 及 `scripts/`、`templates/`、`references/` 完整目录结构；
2. **公开 GitHub 仓库导入**：指定仓库地址、分支/Tag（`ref`）与子目录，自动校验目录并拉取不可变快照；
3. **Markdown 文件导入**：适合单文件 `SKILL.md` 轻量 SOP；
4. **手动在线编辑**：直接在页面编写或迭代正文。

## 二、12 个官方 MCP 插件与自定义扩展

在「**资源库 → 插件**」中，内置官方插件分为「免认证」与「待空间/员工连接」两类：

| 类别 | 官方插件 | 典型业务联动 |
| :--- | :--- | :--- |
| **免认证（2）** | `A 股行情快查`、`Exa 公开资料检索` | 无需填写密钥，挂载到能力包即可按授权调用 |
| **办公与协作（3）** | `飞书云文档`、`钉钉待办`、`腾讯会议纪要` | 读写文档知识库、拉取会议纪要、同步跨平台待办 |
| **业务与研发（4）** | `纷享销客 CRM`、`GitHub`、`微信公众号`、`高德地图` | 商机/客户跟进、PR/Issue 协作、公众号草稿管理、拜访路线规划 |
| **数据与搜索（3）** | `同花顺 A 股行情`、`智谱联网搜索`、`Tavily 联网搜索` | 深度行情查询与多路公开资料联网核验 |

> [!TIP]
> **平台默认多模态能力（云端可选）**：除上述 Skill 与 MCP 外，云端平台还内置 `官方文生图` 与 `官方文生视频` 默认能力；对于耗时/高积分的多模态调用，建议在岗位指令中配置「先出分镜与预估积分，经人工确认后再批量生成」。

### 远程 HTTPS MCP 支持的认证方式

| 认证类型 | 适用说明 |
| :--- | :--- |
| `none`（免认证） | 公开只读或内网受控免鉴权端点 |
| `api_key` / `bearer` | 支持工作区共享连接或员工专属账号，凭据加密存储，运行时由 Backend 注入 |
| `oauth`（OAuth 2.0） | 在员工详情页点击授权，完成浏览器 OAuth 流程与 Token 自动续期（如 GitHub） |

## 三、将资源分配给 AI 员工

1. 打开目标 AI 员工卡片的「**能力包与授权**」，新建或编辑能力包（不能绕过能力包直接绑定散装工具）。
2. 选择所需 Skill（自动锁定当前最新版本）与 MCP 插件，并勾选允许调用的**最小工具子集**。
3. 分别设置该能力包在**私聊、群聊、触发器**三类场景下的允许/拒绝名单（拒绝优先）。
4. 保存后即刻对新会话与新任务生效；如需撤销某插件账号，撤销会影响全部引用该账号的能力包，但仍允许管理员调整或停用能力包本身。
