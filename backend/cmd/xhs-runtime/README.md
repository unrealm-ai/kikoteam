# 小红书运行服务

KIKO 在员工能力包抽屉中配置小红书账号。一个员工可以有多个独立账号连接，一个能力包可以引用多个连接，同一连接也能被多个包引用。扫码在抽屉内暂存，保存能力包才提交绑定与引用；停用包保留账号和数据卷。工作区没有默认账号。

执行任务从当前仍有效的能力包汇总能用的账号，只加载一次 KIKO 小红书 MCP。主对话不加载。模型选择的小红书内部用户 ID 不等于显示号；后端以本轮许可、连接 ID 和容器实际登录身份核对。发布和评论先建立固定内容提案，模型按本轮 Skill 和用户要求决定是否复用现有人机确认流程，再提交原提案；不是所有操作都要求确认。发送接口不校验确认卡文字或审批记录，仍校验本轮账号授权、容器登录身份与防重；不确定的发送结果不要自动重试。扫码和凭据接口不提供给模型。

图文或视频发布均走 `xhs_propose_note` 生成提案、`xhs_submit_note` 正式提交（评论对应 `xhs_propose_comment` 与 `xhs_submit_comment`，账号查询为 `xhs_list_accounts`）：图文用 `image_paths`（1–9 张，每张最多 32 MB），视频用 `video_path`（当前会话项目内单个 MP4，最多 500 MB），不能混传。提案只保存路径和内容指纹，提交时重新核对文件；文件流式传到隔离容器并再次校验内容指纹，上游只收到容器内的临时路径，不接收用户提供的 URL。

## 本地 Compose：按需启动

全新安装首次运行 `./start.sh` 时，会生成并保存一次 `KIKO_XHS_RUNTIME_TOKEN`，让 Backend 预先接入小红书；正常启动不会下载小红书镜像、创建专用网络或启动管理服务。在员工插件里点「扫码添加账号」后，Backend 通过本地专用目录发出启动信号；宿主启动器只准备并启动小红书管理服务，不重启 Backend、Engine 或 PostgreSQL。服务就绪后才创建扫码草稿、独立账号容器和数据卷。仅浏览插件不启动服务；`./start.sh xhs` 保留为排障兜底。

已绑定账号的授权发布或评论提案也会准备服务。服务还没起来时，提交原提案不会领取发送权或实际发送，可以在就绪后用原提案重试；已领取而结果未知的发送仍不重试。

Local startup leaves the broker stopped until a QR scan or authorized account use. A cold broker does not consume a submission before it is ready; unknown outcomes after a send is claimed are never retried automatically.

已有安装不自动重写 `.env`，也不轮换已有令牌。若旧 Backend 还没接入，在下次计划中的正常启停前，在本地 `.env` 设置一次 `KIKO_XHS_RUNTIME_TOKEN=<高熵 32+ 字符>`（可用 `openssl rand -hex 32`，勿提交），由正常启动加载。已完成接入后，单独启动或重试不需要再改配置。

- 上游镜像锁定 `xpzouying/xiaohongshu-mcp:v2.7.6` 的 digest。它不是小红书官方 API。KIKO 只对接原项目的 REST，不引入其源码，也不直通其 MCP。
- Compose 模式下，账号容器只加入小红书专用网络，没有宿主机发布端口。Backend 和 Agent 都不挂 Docker socket。只有独立管理服务有 Docker 权限；部署方应把它和管理凭据限制在可信环境，不给用户或模型。
- 数据卷保存账号 Cookie，KIKO 数据库只保存账号标识与绑定关系。管理密钥必须稳定保存，不能随重启重生成。更换密钥或迁移网络需要停服规划和重建容器，保留正确的数据卷。
- `./start.sh down` 停止 Compose 常驻服务，专用网络和已有账号状态保留。不应通过删除数据卷来停用能力包。
- 可独立在宿主机运行管理服务；默认监听 `127.0.0.1:18160`，新容器端口只映射到宿主机 loopback。配置 `KIKO_XHS_RUNTIME_NETWORK` 后改用专用 Docker 网络上的容器地址，无宿主机端口。
- 运行服务对调用端只开放固定功能，不是通用代理。关联 ID 是账号连接或扫码草稿的 UUID；外部登录凭证不会经过浏览器或模型。短期限频不能完全代替运行资源回收，部署方需要监控容器与待绑定数据卷。不要将当前本地配置直接作为多租户托管部署。

上游来源：[v2.7.6 REST 契约](https://github.com/xpzouying/xiaohongshu-mcp/blob/v2.7.6/docs/API.md)、[Apache-2.0 项目许可证](https://github.com/xpzouying/xiaohongshu-mcp/blob/v2.7.6/LICENSE)。镜像其他组件的许可证不由此文档推定。

## Local Compose: start on demand

On a fresh install, the first run of `./start.sh` generates and saves a stable `KIKO_XHS_RUNTIME_TOKEN` and configures Backend to use it. The standard startup does not pull XHS images, create its network, or start its broker. Click the QR-code binding button. After authorization, Backend signals the local host launcher to start only that broker. After it is ready, the scan creates the account draft, container and volume. Browsing plugins does not start the broker. `./start.sh xhs` is a troubleshooting fallback; neither path restarts Backend, Engine, or PostgreSQL.

Existing installations keep their `.env` and any existing token. If Backend was never configured for XHS, set a stable private token in `.env` (e.g., with `openssl rand -hex 32`; never commit it) and let the next planned normal startup load it once. You can then start or retry the broker independently.
