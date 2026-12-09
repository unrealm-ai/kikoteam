---
title: "更新日志（Changelog）"
seoTitle: "更新日志：KIKO（kikoteam.com）版本演进与能力上新"
description: "记录 KIKO（Kikoteam，kikoteam.com）近期核心产品迭代、官方 MCP 插件与 AI 员工市场模板上新、以及站点文档与博客基础设施建设。"
directAnswer: "本页按时间倒序记录 KIKO（Kikoteam，kikoteam.com）的公开演进里程碑，涵盖官方文档与博客上线、电商 4 大官方岗位模板、微信公众号草稿插件、统一任务与协同中心以及官方模型积分体系。"
category: deployment
order: 3
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: changelog
tags: ["更新日志", "Changelog", "版本发布"]
keywords: ["KIKO更新日志", "Kikoteam Changelog", "AI员工新功能"]
related:
  - /docs/overview/
  - /docs/employee-market/
  - /docs/skills-and-mcp/
faq:
  - q: "在哪里查看最细粒度的源码提交记录？"
    a: "完整开源提交与 Release 说明均托管在 https://github.com/unrealm-ai/kikoteam，欢迎通过 GitHub Issues 提交需求或问题反馈。"
---

本页记录 **KIKO（Kikoteam，`kikoteam.com`）** 面向用户与自托管运维的关键里程碑。更细粒度的代码变更请查阅 [GitHub 仓库提交历史](https://github.com/unrealm-ai/kikoteam)。

## 2026-12

- **公开文档中心与博客上线（`/docs/`、`/blog/`、`/en/docs/`、`/en/blog/`）**
  - 上线零 JS 依赖的静态预渲染文档站与博客站，全面覆盖快速上手、核心概念、模板市场、IM 长连接、Skill/MCP、人工确认治理与生产部署；
  - 每篇公开页面同步生成 `.md` 纯文本镜像、标准 JSON-LD（`TechArticle`/`HowTo`/`BlogPosting`/`FAQPage`/`BreadcrumbList`）、`hreflang`、RSS 2.0 订阅源，以及自动更新的 `sitemap.xml`、`llms.txt` 与 `llms-full.txt`。
- **SEO / GEO / AEO 技术地基**
  - 新增 `robots.txt`、Social Open Graph 卡片（`1200×630`）、统一实体消歧 Schema；收敛后端未知路径 Soft 404，对未知路径返回真实 HTTP `404`。
- **云端 AI 员工市场新增 4 个电商官方精选模板（7 → 11）**
  - 上架 `EC-01 电商设计师`、`EC-02 电商运营工程师`、`EC-03 电商增长工程师`、`EC-04 电商客服`（均附带清晰交付物与 HITL 人工确认边界）。
- **微信公众号官方草稿插件与外部 Agent MCP**
  - 官方插件目录新增微信公众号草稿箱能力，支持按能力包配置多公众号账号与私有社媒账号统一管理；
  - 新增面向外部 Agent 的工作区 MCP 访问能力；
  - 对话任务卡片新增实时子会话活动展示。

## 2026-11

- **任务与协同中心升级（2026-11-20）**
  - 左侧「任务」导航统一收口为 **任务记录、协作事项看板、待人工确认、任务空间** 四个视图；强化人工确认权限隔离（仅指定确认人或来源任务有权限成员可见完整详情与答复）。
- **AI 员工市场与官方模型积分上线（2026-11-18）**
  - 推出「AI 员工市场」作为主导航默认入口，支持官方精选与工作区模板三步创建；
  - 推出平台官方托管模型代理（`modelproxy`）与统一积分账单管理；
  - 完成统一人员/群选择器（`PlatformIdentityPicker`）、员工统一使用配置（`usage-config`）、TaskSpace 工作目录授权及自动化触发器通知群安全解析。
- **Web 固定私聊与可靠 SSE 事件流（2026-11-17）**
  - 上线基于可靠事件序号的 SSE 续读与消息/工具快照归并，支持任务执行期间前台持续对话不阻塞，内置 6 类任务委派卡片与安全 Markdown 渲染。
