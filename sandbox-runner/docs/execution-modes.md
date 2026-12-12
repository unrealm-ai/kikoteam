# Environment 执行模式

Backend 负责分配 Environment 和 Session。接单的 Agent Engine 继续管理 Pi / Codex，并直接为 Environment 启动一个 Runner。本机进程模式用子进程承载 Runner，Podman 容器模式用一个 rootless 容器承载 Runner、builtin MCP 和它们启动的命令。两种模式共用分配、工具授权、停止、项目文件和会话恢复协议。

## 身份与归属

| 对象 | 标识 | 归属与寿命 |
| --- | --- | --- |
| Environment | `environment_id` | 普通 Conversation 的 chat 和派生任务共享一个项目。TaskSpace 的每个执行 Session 各自拥有一个环境。环境随业务对象长期保留。 |
| 实例代次 | `environment_id` 和 `instance_generation` | Backend 为每次新放置递增代次。创建重试复用本代，只有当前代可以领取新的执行授权。 |
| 底层资源 | `provider_instance_id` | Podman 记录当前代的完整容器 ID，进程模式留空。 |
| Session | `session_id`、分配代次和 `turn_id` | 每个 Session 有独立的 Pi 历史、工具 Token、执行窗口和命令账本。同一容器可以承载多个获准的 Session。 |

迁移 161 直接沿用原环境 UUID，在 `manager_engines` 增加 `sandbox_mode`，在 `manager_conversation_sandboxes` 增加 `sandbox_mode`、`instance_generation` 和 `provider_instance_id`。Backend、Engine 和 Runner 共用一份 Go 身份契约。[迁移](../../event-hub/database/postgres/migrations/000161_environment_instances.sql) · [共享契约](../../contracts/environment/environment.go)

## 创建、执行和回收

1. Engine 启动时读取模式。容器模式在后台独立协程中验证 rootless Podman 和本地镜像，解析镜像 ID 并在本次 Engine 生命周期内使用该 ID（不阻塞心跳）。Backend 按原有容量和健康度选择 Engine；混合部署时，只要存在健康的 `podman` Engine，就不会将 `podman` 环境静默降级到 `process` Engine。
2. 管理 Engine 在本机创建 Runner。同一环境同一代使用确定的容器名，并以标签校验环境、代次和 Engine 启动身份。Engine 先把 Podman 返回的容器 ID 登记到 Backend（`preparing`），再启动容器。Runner 通过标准输入一次性接收限定配置凭据和管理凭据，显式携带 `sandbox_mode` 与 `instance_generation`。
3. Runner 向 Backend 领取当前归属与代次配置。Engine 通过本机动态映射端口核对 Runner 的环境、管理 Engine、代次和启动 ID，上报就绪后才交出端点。Pi / Codex 使用既有的 `prepare` 和执行窗口协议。容器模式仅把每个 Session 的 MCP 请求转发至容器内原有的 builtin，工具 Token、流式响应和命令账本沿用原实现。
4. 单个 Session 停止时，Runner 关闭它的窗口和命令组。其他 Session 继续使用共享项目和容器。普通空闲释放只释放该 Session 的 Pi 和 builtin。业务父级归档、成员停稳后，Backend 授权回收整代实例，项目、历史和账本保留。
5. Podman 模式下，Backend 连续 15 秒收不到 Engine 心跳，就释放该 Engine 管理的容器代次。单个容器退出、消失或持续无响应时，由仍在线的 Engine 上报失联。两条路径都撤销该环境的旧分配，有待处理工作时立即进入原会话调度流程。接单的健康 Engine 按当前模式创建新实例，继续使用原 Environment、项目和会话历史。进程模式沿用原生命周期文件锁接管。

容器探测失败会暂停接收新分配。旧容器的 Runner 发现当前代配置已撤销，或持续取不到配置，会自行退出，Podman 自动移除容器。新实例将执行中的旧 Turn 标为中断，继续消费队列。已释放容器的后台命令保留账本记录和未知结果，活动计数按当前实例计算。[调度与接管](../../backend/internal/manager/repository/engine_recovery.go) · [容器生命周期](../../agent-engine/internal/runtime/podman.go) · [Runner 协议](../contracts/openapi.yaml)

## 挂载、资源限制与信任范围

两种模式的 Runner 持久状态统一保存在 `workspaces/<w>/environments/<environment_id>/sessions/<sid>/runner`（不再在模式间搬移目录；历史旧布局 `workspaces/<w>/sessions/<sid>/runner` 会在首次启动时自动单向迁移）。下表中持久路径均相对于 `KIKO_STORAGE_LOCAL_ROOT`，容器内挂载到与宿主机相同的绝对路径：

| 宿主来源 | 容器路径 | 权限 |
| --- | --- | --- |
| `workspaces/<w>/projects/conv-<id>`、`session-<id>` 或 `task-<id>` | 同绝对路径 | 读写，Backend 和工具可直接交接附件与产物 |
| `workspaces/<w>/environments/<environment_id>/sessions` | 同绝对路径 | 读写，含本环境各 Session 的 Runner Token 和账本 |
| `official/skills`、`workspaces/<w>/skills` | 同绝对路径 | 只读，供固定版本的 Skill 脚本运行 |
| 节点 `KIKO_CONTEXT_ROOT/<项目名>` | 同绝对路径 | 只读，Engine 可为后来加入的 Session 添加已授权的 Skill 链接 |

Engine 从受信任的归属 ID 推导路径，拒绝挂载源中的符号链接。Pi 的私有配置、模型密钥、数据库连接和 Podman 控制接口仅保留在 Engine 一侧。[挂载实现](../../agent-engine/internal/runtime/container_paths.go) · [Session 恢复入口](../../agent-engine/internal/runtime/worker.go)

容器使用非 root 用户、独立文件系统视图和 PID、IPC、网络命名空间，根文件系统只读，禁用附加 capabilities 和提权，并施加单容器限额（`--memory=2g`、`--pids-limit=256`、`--ulimit=nproc=256:256`、`--tmpfs=/tmp:rw,nosuid,nodev,size=512m`）。容器内 Runner 固定监听 `18081/tcp`，只向 Engine 的 `127.0.0.1` 发布动态端口。任意 shell 与同一 Environment 中其他 Session 共享容器和该环境的账本，能够读取挂载的 Skill 树，且保留出站网络访问。隔离单位是 Environment。[MCP 转发](../internal/runner/container_mcp.go) · [安全模型](../../SECURITY.md)

## 配置与部署

| Engine 配置 | 用途 |
| --- | --- |
| `KIKO_SANDBOX_MODE=process` | 默认值。保持原有本机子进程启动方式，适用于本地 Docker Compose（`./start.sh`）与原生启动。 |
| `KIKO_SANDBOX_MODE=podman` | 由接单的 Agent Engine 通过 rootless Podman 为每个 Environment 创建隔离容器（支持 Docker 容器内嵌套 Podman 与宿主机原生启动）。配置值拼错时 Engine 启动报错。 |
| `KIKO_SANDBOX_IMAGE` | 可选。指定已装入该 Engine 的 Podman 存储、含匹配 Runner 和 builtin 的镜像，默认 `localhost/kikoteam/sandbox:local`。 |
| `KIKO_SANDBOX_BACKEND_URL` | 可选。容器内 Runner 领取配置使用的地址，默认沿用 `KIKO_BACKEND_URL`。macOS 配合 Podman Machine 且 Backend 在宿主回环监听时，可设为 `http://host.containers.internal:<端口>`。 |

**容器内嵌套 Podman（Docker Compose / 生产容器部署）**　官方 `ghcr.io/unrealm-ai/kikoteam/agent-engine` 镜像已内置 rootless Podman（`crun`、`slirp4netns`、`fuse-overlayfs`）及容器内配置，挂载独立命名卷到 `/var/lib/kiko-podman` 即可使用 `overlay` 存储驱动（无需慢速 VFS）。本地部署只需在 `.env` 设置 `KIKO_SANDBOX_MODE=podman` 后运行 `./start.sh`（自动附加 `deploy/local/compose.podman.yaml` 并构建装载本地 `sandbox` 镜像）；生产部署则将 `KIKO_SANDBOX_IMAGE` 指向对应版本的 `ghcr.io/unrealm-ai/kikoteam/sandbox@sha256:...` 并在 `podman-storage` 卷内提前拉取。

**宿主机原生 Engine + Rootless Podman**　也可以直接在本机以非 root 账号启动 Engine，构建或拉取 `sandbox` 镜像后设置 `KIKO_SANDBOX_MODE=podman`：

```sh
podman build --target sandbox -f agent-engine/Dockerfile -t localhost/kikoteam/sandbox:local .
export KIKO_SANDBOX_MODE=podman
```

Linux 上使用同一 rootless 账号和 Podman 存储；启用 SELinux 的节点须为业务挂载目录配置允许容器访问的卷标签。macOS 上启动 Podman Machine，并把持久根和节点 Skill 根放在虚拟机共享路径内。稳定的 `KIKO_ENGINE_HOST_ID` 对应一个实际节点及其 Podman 存储。

**切换新旧会话**　先应用迁移 161 并更新 Backend，再将所有接单的 Engine 按目标 `KIKO_SANDBOX_MODE` 停稳后重启。已有聊天和任务下次执行时自动沿用原 `environment_id`、`session_id`、Pi 历史、项目目录以及统一路径下的 Runner 账本与 Token，无需来回搬移目录。[调度契约](../../backend/contracts/internal/openapi.yaml)

## 验证入口

`TestManagerRuntimePodman` 复用现有 PostgreSQL、Backend、Pi 和 builtin 端到端用例。模型端提供确定性响应，Engine 和工具调用真实运行。用例覆盖上传与产物、同环境任务共享、定向停止、普通退出、Engine 退出后的跨宿主接管、Engine 在线时移除或暂停容器后的重建，以及同一聊天和任务在两种模式间切换后的历史、项目和账本。数据库回归验证容量释放、队列保留和过时回报。

```sh
KIKO_RUNTIME_E2E=1 KIKO_TEST_PODMAN_IMAGE=localhost/kikoteam/sandbox:local \
  go test -count=1 -run '^TestManagerRuntimePodman$' ./internal/platform/repository
```

运行前设置 `BACKEND_TEST_DATABASE_URL`，安装 Engine 与 builtin 的 Node 依赖并完成两个组件的构建。Podman 应能访问测试目录和测试 Backend。原生进程回归使用同一模块的 `TestManagerRuntimeChatEndToEnd`。[端到端用例](../../backend/internal/platform/repository/manager_runtime_e2e_test.go) · [接管与隔离断言](../../backend/internal/platform/repository/manager_podman_test.go)
