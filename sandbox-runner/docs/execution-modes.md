# Environment 执行模式

Backend 负责分配 Environment 和 Session。接单的 Agent Engine 继续管理 Pi，并直接为 Environment 启动一个 Runner。本机进程模式用子进程承载 Runner，Podman 容器模式用一个 rootless 容器承载 Runner、builtin MCP 和它们启动的命令。两种模式共用分配、工具授权、停止、项目文件和会话恢复协议。

## 身份与归属

| 对象 | 标识 | 归属与寿命 |
| --- | --- | --- |
| Environment | `environment_id` | 普通 Conversation 的 chat 和派生任务共享一个项目。TaskSpace 的每个独立 Task 各自拥有一个环境。环境随业务对象长期保留。 |
| 实例 | `environment_id` 和 `instance_generation` | Backend 为每次新放置登记一代。创建重试复用本代，同时只有当前代可以领取新的执行授权。 |
| 底层资源 | `provider_instance_id` | Podman 记录完整容器 ID，进程模式使用 Engine 持有的进程句柄，资源 ID 留空。将来接入 E2B 时，先后创建的 Sandbox 各自占一条实例记录。 |
| Session | `session_id`、分配代次和 `turn_id` | 每个 Session 有独立的 Pi 历史、工具 Token、执行窗口和命令账本。同一容器可以承载多个获准的 Session。 |

迁移 161 直接沿用原环境 UUID，将已有 Engine 和环境登记为 `process`。当前管理者、模式和代次保存在原环境表，历代容器 ID 和状态保存在 `manager_environment_instances`。旧内部路由和响应中的 `sandbox_id` 继续表示同一环境 UUID。Backend、Engine 和 Runner 共用一份 Go 身份契约。[迁移](../../event-hub/database/postgres/migrations/000161_environment_instances.sql) · [共享契约](../../contracts/environment/environment.go)

## 创建、执行和回收

1. Engine 启动时读取模式。容器模式先验证 rootless Podman 和本地镜像，解析镜像 ID 并在本次 Engine 生命周期内使用该 ID。Backend 按原有容量和健康度选择 Engine，将新环境及首代实例与 Session 分配一同提交。同一代的后续 Session 回到当前管理者。已有环境重新放置时，Backend 同样使用接单 Engine 的当前模式，并将它记录在新一代实例上。
2. 管理 Engine 在本机创建 Runner。同一环境同一代使用确定的容器名，并以标签校验环境、代次和 Engine 启动身份。Engine 先把 Podman 返回的容器 ID 登记到 Backend，再启动容器。创建结果或应答丢失时，从同一代已登记的资源继续。Runner 通过标准输入一次性接收限定配置凭据和管理凭据。
3. Runner 向 Backend 领取当前归属。容器模式的凭据还绑定实例代次。Engine 通过本机动态映射端口核对 Runner 的环境、管理 Engine、代次和启动 ID，上报就绪后才交出端点。Pi 使用既有的 `prepare` 和执行窗口协议。容器模式仅把每个 Session 的 MCP 请求转发至容器内原有的 builtin，工具 Token、流式响应和命令账本沿用原实现。
4. 单个 Session 停止时，Runner 关闭它的窗口和命令组。其他 Session 继续使用共享项目和容器。普通空闲释放只释放该 Session 的 Pi 和 builtin。业务父级归档、成员停稳后，Backend 授权回收整代实例，项目、历史和账本保留。
5. Podman 模式下，Backend 连续 15 秒收不到 Engine 心跳，就释放该 Engine 管理的容器代次。单个容器退出、消失或持续无响应时，由仍在线的 Engine 上报失联。两条路径都撤销该环境的旧分配，有待处理工作时立即进入原会话调度流程。接单的健康 Engine 按当前模式创建新实例，继续使用原 Environment、项目和会话历史。进程模式沿用原生命周期文件锁接管。

整个过程沿用原有 Engine 心跳和 Runner 管理入口。容器探测失败会暂停接收新分配。旧容器的 Runner 发现当前代配置已撤销，或持续取不到配置，会自行退出，Podman 自动移除容器。新实例将执行中的旧 Turn 标为中断，继续消费队列。故障代在实例历史中记为 `unknown`。已释放容器的后台命令保留账本记录和未知结果，活动计数按当前实例计算。[调度与接管](../../backend/internal/manager/repository/engine_recovery.go) · [容器生命周期](../../agent-engine/internal/runtime/podman.go) · [Runner 协议](../contracts/openapi.yaml)

## 挂载、网络与信任范围

下表中持久路径均相对于 `KIKO_STORAGE_LOCAL_ROOT`。每个容器只挂载以下业务目录。

| 宿主来源 | 容器路径 | 权限 |
| --- | --- | --- |
| `workspaces/<w>/projects/conv-<id>` 或 `task-<id>` | 原项目绝对路径 | 读写，Backend 和工具可直接交接附件与产物 |
| `workspaces/<w>/environments/<environment_id>/sessions` | `workspaces/<w>/sessions` | 读写，含本环境各 Session 的 Runner Token 和账本 |
| `official/skills`、`workspaces/<w>/skills` | 各自原绝对路径 | 只读，供固定版本的 Skill 脚本运行 |
| 节点 `KIKO_CONTEXT_ROOT/<项目名>` | 节点上的同一路径 | 只读，Engine 可为后来加入的 Session 添加已授权的 Skill 链接 |

Engine 从受信任的归属 ID 推导路径，拒绝挂载源中的符号链接。首次使用时准备目录，已使用过容器的环境必须找回原项目和状态目录。Session 重新分配后先打开持久账本，经活动核验再领取新任务。Pi 的私有配置、模型密钥、数据库连接和 Podman 控制接口仅保留在 Engine 一侧。[挂载实现](../../agent-engine/internal/runtime/container_paths.go) · [Session 恢复入口](../../agent-engine/internal/runtime/worker.go)

容器使用非 root 用户、独立文件系统视图和 PID、IPC、网络命名空间。根文件系统只读，禁用附加 capabilities 和提权。容器内 Runner 固定监听 `18081/tcp`，只向 Engine 的 `127.0.0.1` 发布动态端口。内置工具仍绑定容器内回环端口。容器管理与工具调用分别使用各自的凭据。任意 shell 与同一 Environment 中其他 Session 共享容器和该环境的账本，能够读取挂载的 Skill 树，且保留出站网络访问。隔离单位是 Environment。[MCP 转发](../internal/runner/container_mcp.go) · [安全模型](../../SECURITY.md)

## 配置与部署

| Engine 配置 | 用途 |
| --- | --- |
| `KIKO_SANDBOX_MODE=process` | 默认值。保持原有本机启动方式，依赖为现有 Runner、Pi 和 builtin。 |
| `KIKO_SANDBOX_MODE=podman` | 在接单的 Engine 本地通过 Podman 创建环境。配置值拼错时 Engine 启动报错。 |
| `KIKO_SANDBOX_IMAGE` | 可选。指定已装入该 Engine 的 Podman 存储、含匹配 Runner 和 builtin 的镜像。Compose 默认导入随当前构建打包的镜像，原生 Engine 默认取 `localhost/kikoteam/sandbox:local`。 |
| `KIKO_SANDBOX_BACKEND_URL` | 可选。容器内 Runner 领取配置使用的地址。默认沿用 `KIKO_BACKEND_URL`。原生 macOS 配合 Podman Machine 且 Backend 在宿主回环监听时，可设为 `http://host.containers.internal:<端口>`。 |

**本地 Compose**　在项目 `.env` 设置 `KIKO_SANDBOX_MODE=podman` 后运行 `./start.sh`。启动器选择 `podman-engine` 构建目标，复用同次构建的 Runner 工具镜像。Engine 以部署账号运行本地 Podman，存储保存在该 Engine 的专用卷。外层主机需允许非特权用户命名空间、subuid/subgid、网络设备 `/dev/net/tun` 和卷写入。Compose 为整个 Engine 设置 4 GiB 内存和 2048 个进程的上限。外层 Engine 可建立嵌套命名空间，内层工具继续使用 Podman 的默认 seccomp 配置。[Compose 配置](../../deploy/local/compose.podman.yaml) · [构建目标](../../agent-engine/Dockerfile)

常规发行的 Agent Engine 镜像基于 `process-engine` 构建，默认使用进程模式。自管 Compose 使用上述 `podman-engine` 目标和配套配置部署容器模式。

**原生 Engine**　在仓库根目录构建工具镜像，再按原方式启动 Engine。Linux 上使用同一 rootless 账号和 Podman 存储。macOS 上启动 Podman Machine，并把持久根和节点 Skill 根放在虚拟机共享路径内。启用 SELinux 的节点须为业务挂载目录配置允许容器访问的卷标签。稳定的 `KIKO_ENGINE_HOST_ID` 对应一个实际节点及其 Podman 存储。

```sh
podman build --target sandbox -f agent-engine/Dockerfile -t localhost/kikoteam/sandbox:local .
export KIKO_SANDBOX_MODE=podman
```

**切换新旧会话**　在项目 `.env` 修改 `KIKO_SANDBOX_MODE` 后运行 `./start.sh`。启动器先让旧 Engine 收尾，再启动新配置的 Engine。已有聊天和任务下次执行时自动使用新模式，沿用原 `environment_id`、`session_id`、Pi 历史和项目。多 Engine 部署应将所有接单的 Engine 按同一目标模式重启。首次升级先应用迁移 161 并更新 Backend。[调度契约](../../backend/contracts/internal/openapi.yaml)

每次启动新实例前，Engine 按 Backend 提供的成员清单检查上一次所在的目录。切入 Podman 时，把各 Session 已存在的 `runner/` 整目录原子移入环境专用目录。切回进程模式时按同一路径映射反向移动。两种模式下 builtin 看到的绝对路径相同，SQLite 的归属校验、工具 Token 和命令记录均可继续使用。中途重启会跳过已移动的目录，继续处理其余 Session。若两侧已有各自的账本，Engine 报告冲突并保留两份数据。[目录交接](../../agent-engine/internal/runtime/container_paths.go)

## 验证入口

`TestManagerRuntimePodman` 复用现有 PostgreSQL、Backend、Pi 和 builtin 端到端用例。模型端提供确定性响应，Engine 和工具调用真实运行。用例覆盖上传与产物、同环境任务共享、定向停止、普通退出、Engine 退出后的跨宿主接管、Engine 在线时移除或暂停容器后的重建，以及同一聊天和任务在两种模式间切换后的历史、项目和账本。数据库回归验证容量释放、队列保留和过时回报。可在 Backend 模块运行以下命令，数据库使用测试专用连接，测试创建独立 schema。

```sh
KIKO_RUNTIME_E2E=1 KIKO_TEST_PODMAN_IMAGE=localhost/kikoteam/sandbox:local \
  go test -count=1 -run '^TestManagerRuntimePodman$' ./internal/platform/repository
```

运行前设置 `BACKEND_TEST_DATABASE_URL`，安装 Engine 与 builtin 的 Node 依赖并完成两个组件的构建。Podman 应能访问测试目录和测试 Backend。原生进程回归使用同一模块的 `TestManagerRuntimeChatEndToEnd`。[端到端用例](../../backend/internal/platform/repository/manager_runtime_e2e_test.go) · [接管与隔离断言](../../backend/internal/platform/repository/manager_podman_test.go)
