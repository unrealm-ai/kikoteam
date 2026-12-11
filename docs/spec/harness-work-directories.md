# Pi 和 CX 的会话目录

内置引擎的持久根沿用 `KIKO_STORAGE_LOCAL_ROOT`（容器默认 `/mnt/kikoteam`，Mac 上直接运行 Engine 默认 `~/.kiko`）；本机 CX 使用独立的宿主机数据根 `KIKO_LOCAL_CODEX_DATA_ROOT`（标准启动在 macOS/Linux 使用 `~/.kiko-codex/checkouts/<checkout-key>/`）。两个根不能相同或相互嵌套，都采用同样的相对目录名。KIKO 始终按工作区 ID 和执行 Session ID 分目录，不以业务会话、员工名称或原生 thread ID 替代。

| 内容 | 位置 |
| --- | --- |
| Pi 会话记录与 JSONL | `<数据根>/workspaces/<workspace_id>/sessions/<session_id>/pi/`，保持不变 |
| CX 会话对应记录 | 各自数据根下与 Pi 同样层级的 `cx/session.json`，只记协议和原生 thread ID；数据库仍为权威，不用此文件恢复线程 |
| 内置 API CX 的原生状态 | `<Engine 数据根>/codex/`（其托管 App Server 的 `CODEX_HOME`） |
| 本机 CX 的原生状态 | `<本地 CX 数据根>/codex/`（宿主机 App Server 的 `CODEX_HOME`）；App Server 照常按自己的格式组织 `sessions/` |
| 当前目录 | 内置 Pi 和 API CX 都用 Engine 节点临时根的 `<session_id>/work`；标准启动的本机 CX 用宿主机 `~/.kiko-codex/cwd/<workspace_id>/<session_id>/work/` |

新建 `work/` 只提供当前目录，不复制 Runner 文件，也不写入 `.agents`。项目文件和命令仍走 Runner MCP。目录分开不代表同 UID 下的系统级文件隔离。

普通 Compose 不为 API Codex 声明独立卷；主数据盘须对 Engine 运行用户可写。本地 CX 的容器拓扑额外挂载宿主机数据根的 `workspaces/`，供 Engine 建立 Session 目录；连接和启动请求目录是独立挂载。同级的 `codex/` 不挂入容器。带外启动的宿主机 App Server 使用本机数据根下的 `codex/`；[标准启动](../../agent-engine/docs/local-codex-engine-lab.md#本地-docker-拓扑)用 Codex CLI 0.174+ 复用同一份文件型登录，不复制登录凭据，也不导入个人历史、配置或插件。

本机 CX 的 checkout key 取自仓库物理绝对路径。移动或重命名仓库时，同一台机器上的同一工作区和 Session 仍使用同一个 `cwd`；其他 Session 不共用工作目录。每个 checkout 的连接、原生历史和 CX 会话记录仍使用原有布局，不因新 `cwd` 共享。旧 `cx/work/` 不迁移或清理。移动后如果没有迁移原生历史，数据库中的 thread ID 虽然不变，旧会话仍不能自动续跑。不要静默回退成新会话。自管连接未配置独立 cwd 根时沿用 `cx/work/`。

[Engine 路径回归](../../agent-engine/internal/runtime/codex_work_directory_test.go) 覆盖 Pi 路径不变、主数据盘下的会话目录、独立 ID、宿主路径映射和无效/符号链接路径拒绝。
