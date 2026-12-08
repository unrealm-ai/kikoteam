# 官方图生图

用户上传商品 PNG，让 KIKO 助手转派给电商设计师改色。设计师收到原始商品图，提交独立的编辑结果，用户可以下载完整分辨率 PNG，并继续使用最初上传的文件。

## 分发和启用

复用平台全员继承的 `image-generation` 插件。目录升级发布第二个工具 `edit_image`。旧配置保留原有出图行为，编辑初始关闭。管理员使用当前网关、凭据、模型和返回格式单独测试编辑，预览合格后启用。编辑测试凭证与操作者、配置版本、模型、地址、凭据、协议及操作绑定。修改供应商相关字段后，启用编辑需要重新测试。单价、限额调整沿用已通过的验证。新轮次按当前配置固定工具，停用后拒绝新的编辑准入。

## 输入和交付

`edit_image({source:{kind,id},prompt,aspect_ratio:"square",request_key})` 一次接收一个 PNG。支持当前输入可读的附件（`attachment`）、已发布的任务产物（`artifact`）及分配给当前承办事项的工作文件（`work_file`）。附件 ID、产物 ID、事项文件 ID 由平台工具或任务上下文返回。后端按当前工作区、任务和执行身份解析，验证图像类型、大小和尺寸，固定实际输入字节的摘要。模型无须搬运图片内容或提供下载地址。

转派时交接方显式附上商品图文件路径。平台发布该版本并为承办事项创建文件授权。设计师通过当前事项取得文件 ID；编辑后调用 `save_artifact_to_task_card` 发布 PNG，用 `work_item_submit_result` 的 `file_paths` 交回原图，用户通过现有受权文件下载接口获取结果。

## 供应商与费用

平台后端以 multipart 调用配置地址下的 `/images/edits`，发送文件字段 `image` 和 `model`、`prompt`、`size=1024x1024`、`n=1`；显式 Base64 协议另传 `response_format=b64_json`。源图和输出分开存储，验收输出 PNG 后走现有图片归档与结算。

文生图与图生图共用每张单价、并发及工作区 UTC 日配额。以 5 积分配置为例，一个成功编辑结果归属承办员工的付款账户，扣 5 积分。上传、转派、重读、发布和下载均不产生图片扣费。管理员探测不产生员工流水。准入固定单价与操作，幂等键在工作区和任务内唯一。相同键、参数和来源 ID 在重新验证来源授权后返回已有记录；重试沿用首次受理的摘要。附件首次编辑时另存不可变版本。更改来源或提示词会返回冲突，需要使用另一版本时提交新键。明确拒绝不扣费，供应商结果不确定进入待核对，禁止自动重发。

输入 PNG 最大 32 MiB、任一边最多 8192 像素、总像素最多 1600 万。超限或无法完整解码时在平台本地拒绝。

## 接口与数据

管理员沿用默认插件设置与测试接口。测试体增加 `operation=edit`，保存时传 `edit_enabled` 和独立的 `edit_receipt`。员工运行协议返回现有 generation ID、状态、费用、结果路径和尺寸。

| PostgreSQL 对象 | 字段及约束 |
| --- | --- |
| platform_image_generation_config_versions | 每版增加编辑开关和验证时间，历史版本默认关闭 |
| platform_image_generations | operation 记录 generate 或 edit，历史默认为 generate；复用原有准入唯一键与结算状态 |
| platform_image_generation_inputs | generation_id 主键关联单次编辑；记录来源类型、引用 ID、版本摘要、MIME、字节数与尺寸 |
| platform_credit_ledger | 沿用按生成记录唯一的图片流水，同一结果只能结算一次 |

## 验收

在本地上传带有可识别颜色的商品 PNG，委派电商设计师改色，校验供应商收到的文件与上传一致。用相同意图重试，下载承办结果，核对颜色、尺寸、文件摘要和源图，并独立检查供应商调用次数、钱包差额及流水行数。另验证未开启编辑、无权读取、输入非法及请求键冲突。

本地验收入口为 Backend repository 包的 `TestManagerRuntimeImageEditHandoff`。提供隔离 PostgreSQL 的 `BACKEND_TEST_DATABASE_URL`、已安装的 Engine/Pi 运行依赖并设置 `KIKO_RUNTIME_E2E=1`，即可用本地模拟供应商重跑。真实兼容网关模式另设 `KIKO_TEST_IMAGE_EDIT_MODEL` 与包含 API 版本前缀的 `KIKO_TEST_IMAGE_EDIT_BASE_URL`，向编译后的测试二进制通过标准输入提供密钥。一次验收包含两次平台配置探测和一次员工编辑。

2026-11-29 已完成本地真实兼容网关验收。输入为合成的红色瓶身商品图，下载结果为 1024 × 1024 的绿色瓶身 PNG；原始上传内容校验一致，同一请求键重放后积分从 20 变为 15，图片流水一条。对话模型的决策由测试驱动，Backend、Engine、Pi、MCP、事项、文件下载和积分结算走正常入口。
