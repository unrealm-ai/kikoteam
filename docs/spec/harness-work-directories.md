# Pi 和 CX 的会话目录

内置引擎的持久根沿用 `KIKO_STORAGE_LOCAL_ROOT`（容器默认 `/mnt/kikoteam`，Mac 上直接运行 Engine 默认 `~/.kiko`）；本机 CX 使用独立的 Mac 数据根 `KIKO_LOCAL_CODEX_DATA_ROOT`（默认 `~/.kiko-codex`）。两个根不能相同或相互嵌套，都采用同样的相对目录名。KIKO 始终按工作区 ID 和执行 Session ID 分目录，不以业务会话、员工名称或原生 thread ID 替代。

| 内容 | 位置 |
| --- | --- |
| Pi 会话记录与 JSONL | `<数据根>/workspaces/<workspace_id>/sessions/<session_id>/pi/`，保持不变 |
| CX 会话对应记录 | 各自数据根下与 Pi 同样层级的 `cx/session.json`，只记协议和原生 thread ID；数据库仍为权威，不用此文件恢复线程 |
| 内置 API CX 的原生状态 | `<Engine 数据根>/codex/`（其托管 App Server 的 `CODEX_HOME`） |
| 本机 CX 的原生状态 | `<Mac CX 数据根>/codex/`（Mac App Server 的 `CODEX_HOME`）；App Server 照常按自己的格式组织 `sessions/` |
| 当前目录 | 内置 Pi 和 API CX 都用 Engine 节点临时根的 `<session_id>/work`；本机 CX 用 Mac 上该会话的 `cx/work/` |

新建 `work/` 只提供当前目录，不复制 Runner 文件，也不写入 `.agents`。项目文件和命令仍走 Runner MCP。目录分开不代表同 UID 下的系统级文件隔离。

普通 Compose 不再为 API Codex 声明独立卷；主数据盘须对 Engine 运行用户可写。Mac 可选 Compose 只挂本机 CX 数据根的 `workspaces/`，以便 Engine 在其中创建 Session 工作目录；同级的 `codex/` 不挂入容器。带外启动的 Mac App Server 必须使用本机数据根下的 `codex/`；[本机启动工具](../../agent-engine/tools/start-host-codex-app-server.sh) 使用 macOS Keychain，不复制旧登录文件。旧卷、旧 Mac Codex Home 和单个 rollout 不自动迁移、复制、清空或重绑。

[Engine 路径回归](../../agent-engine/internal/runtime/codex_work_directory_test.go) 覆盖 Pi 路径不变、主数据盘下的会话目录、独立 ID、宿主路径映射和无效/符号链接路径拒绝。
