---
title: "5 分钟快速上手"
seoTitle: "5 分钟快速上手：云端体验与 Docker 本地一键启动"
description: "指导你在 5 分钟内通过 kikoteam.com 云端版体验样例沙盒，或使用 Docker Compose 在本地一键启动开源 KIKO（Kikoteam）并跑通首个 AI 员工后台任务。"
directAnswer: "体验 KIKO（Kikoteam，kikoteam.com）有两条路径：云端版注册登录后可直接打开 3 个交互式样例沙盒或从市场创建 AI 员工；开源自托管只需克隆 github.com/unrealm-ai/kikoteam 并执行 ./start.sh，访问 http://localhost:18080 完成首个管理员注册与模型测试即可。"
category: getting-started
order: 2
updatedAt: "2026-12-06"
publishedAt: "2026-12-06"
translationKey: quickstart
tags: ["快速上手", "Docker", "部署", "新手指南"]
keywords: ["KIKO快速上手", "AI员工教程", "Docker部署AI员工", "Kikoteam安装"]
related:
  - /docs/overview/
  - /docs/employee-market/
  - /docs/self-hosted-deployment/
steps:
  - name: "选择云端版或拉取开源代码"
    text: "直接访问 https://www.kikoteam.com/ 注册账号，或在本地执行 git clone https://github.com/unrealm-ai/kikoteam.git 与 ./start.sh 启动容器。"
  - name: "注册账号并初始化工作区"
    text: "使用邮箱与密码注册（本地自托管首个成功注册登录的账号自动成为平台管理员），系统自动创建个人工作区。"
  - name: "配置或选择大模型"
    text: "云端版可直接使用官方托管模型；自托管版在「资源库 → 模型」添加 API Key，选择 Chat Completions / Responses / Anthropic Messages 协议并点击测试连接。"
  - name: "从 AI 员工市场创建员工"
    text: "在「AI 员工市场」挑选官方精选模板，按「岗位设定 → 模型与接入 → 确认创建」三步完成实例化。"
  - name: "发起对话并委派首个后台任务"
    text: "在对话工作台发送多步任务指令，系统在前台保持可对话的同时，于后台执行任务并生成可下载交付物。"
faq:
  - q: "本地自托管需要提前安装 Python 或 Node.js 吗？"
    a: "不需要。Docker Compose 部署只需 Git、Docker Engine 与 Docker Compose v2；若本机尚未安装 Docker，./start.sh 会检测系统版本并提供交互式官方安装引导，不会静默提权。"
  - q: "如何获得自托管实例的平台管理员权限？"
    a: "整个实例中第一个成功注册并登录的账号会自动初始化为平台管理员（is_platform_admin），后续可在「设置 → 平台管理 → 用户管理」中为其他成员授予或撤销该角色。"
  - q: "本地启动后需要配置 SMTP 邮箱才能注册吗？"
    a: "不需要。全新本地部署默认未开启 SMTP 时支持邮箱密码直接注册（密码 10–72 个 UTF-8 字节）；如需开启邮箱验证码登录与定向邀请邮件，可在平台管理中配置并测试 SMTP。"
---

无论你想先快速体验云端产品，还是在本地电脑 / 内网服务器拉起完整开源栈，都可以按本指南在 **5 分钟左右** 跑通 KIKO（Kikoteam，`kikoteam.com`）的第一条 AI 员工后台任务。

## 路径一：云端在线体验（零部署）

1. 访问 [https://www.kikoteam.com/register](/register) 注册账号并登录（若平台开启邮箱验证，按提示完成验证码校验）。
2. 进入默认首页 **AI 员工市场**，顶部可直接打开 **3 个使用样例数据的交互式沙盒**：
   - **客诉并行推进**：同一对话同时跟进两单客诉，核查记录并产出报告与话术；
   - **会后主动跟进**：提取会议决议并主动找负责人确认待办；
   - **告警自主排障**：模拟夜间支付成功率告警的排查与恢复流程。
3. 也可点击任意官方精选模板，点击「**用此模板创建**」，按向导绑定模型后即可开始真实任务。

> [!NOTE]
> 样例沙盒均基于脱敏样例数据运行；云端新用户默认赠送体验积分（具体额度与官方模型计费标准以平台「我的积分」页面实时显示为准）。

## 路径二：开源本地一键启动（Docker）

### 1. 环境要求

- **操作系统**：macOS 13.3+（Apple Silicon / Intel）或 Linux（推荐 Ubuntu 22.04+ / Debian 11+）
- **依赖工具**：Git、Docker Engine 与 Docker Compose v2（支持 `docker compose up --wait`）
- **硬件建议**：至少 2 核 CPU、4 GB 可用内存、10 GB 磁盘空间
- **网络要求**：首次启动需拉取基础镜像与构建依赖；运行任务时需能访问所配置的模型 API

### 2. 克隆仓库并执行 `./start.sh`

```sh
git clone https://github.com/unrealm-ai/kikoteam.git
cd kikoteam
./start.sh
```

首次执行 `./start.sh` 会自动完成：

1. 生成权限为 `0600` 的 `.env`（含随机数据库密码与 `KIKO_AUTH_SECRET`）及 `.kiko-local/runtime.env`，并在 `~/.kiko` 初始化持久化目录；
2. 构建 `web`、`backend`、`event-hub`、`agent-engine` 与 `sandbox-runner` 镜像；
3. 启动 `postgres:16.6` 与 `backend`，由 `event-hub` 持 PostgreSQL Advisory Lock 自动执行数据库迁移；
4. 运行 `template-catalog` 同步内置官方 AI 员工模板、12 个官方 Skill 与官方 MCP 插件定义；
5. 启动 `agent-engine` 并向 `backend` 注册心跳。

终端打印访问地址后，在浏览器打开：

```text
http://localhost:18080
```

> [!IMPORTANT]
> 整个实例中**第一个成功注册并登录的账号**会自动获得平台管理员（`is_platform_admin`）权限。请妥善保管该账号与 `.env` 中的 `KIKO_AUTH_SECRET`（初始化后严禁随意更换）。

### 3. 配置第一个大模型

1. 在左侧导航栏打开「**资源库 → 模型**」，点击「**+ 添加模型配置**」。
2. 选择与服务商匹配的协议类型并填写信息：
   - `Chat Completions`：DeepSeek、OpenAI、通义千问、智谱、vLLM / Ollama 兼容接口
   - `Responses`：OpenAI Responses API 兼容服务
   - `Anthropic Messages`：Anthropic Claude 系列及兼容网关
3. 点击「**测试连接**」。Backend 会并行执行文字与图文连通探测并返回脱敏回执；**文字测试通过且回执未过期**后即可保存（API Key 加密存储，保存后不回显）。

### 4. 创建第一位 AI 员工并委派任务

1. 打开「**AI 员工市场**」，选择任一模板（如「行情简报员」「经营数据分析师」「会议跟进专员」或「研发交付助理」）。
2. 点击「**用此模板创建**」，完成三步向导：**岗位设定 → 模型与接入 → 确认创建**。
3. 进入「**对话**」工作台，尝试发送一条需要多步处理的指令：

```text
请查询最近一个交易日的上证指数与沪深 300 表现，
在项目目录中生成一份带交易日期、时间和数据来源的 Markdown 收盘简报。
```

主对话会立即受理并委派一条**后台任务（Task）**。你可以在任务执行期间继续在前台提问或补充要求，完成后直接在任务详情或项目文件树下载产物。

## 接下来推荐阅读

- [接入飞书、钉钉与企业微信长连接](/docs/im-channels/)
- [管理能力包、Skill 与 MCP 插件](/docs/skills-and-mcp/)
- [生产多实例部署与 Nginx 安全路由](/docs/self-hosted-deployment/)
