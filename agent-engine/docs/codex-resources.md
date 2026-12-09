# CX 的技能与业务 MCP

本地登录与 Responses API 两种 CX 共用能力包装配。Pi 不变。普通主对话和任务都从 Manager 读取当前获准资源；纯回报、仅确认、退回整改等受限轮次不额外挂载能力包资源。

- **Skill**：安装方式和版本固定规则沿用 Engine 的 Session 链接。CX 不直接读取 Engine 或 Runner 文件系统；系统提示只列当前获准、允许自动调用的技能名称和说明。固定 Schema 的 `skill_read` 按名称和相对路径读取 `SKILL.md` 或引用文件。Manager 在实际读取时复验当前 Input、执行窗口、作用域、版本仍在获准能力包内以及技能未停用。拒绝越界路径和技能包中的符号链接。文本单次最多 64 KiB；其余文件可使用已有 Runner，通过返回的 Session 别名访问。不提供 CX 原生 Shell 或文件读写权限，裸 Runner 仍维持原有隔离边界。
- **第三方 MCP**：只复用 Manager 为当前 Input 签发的，当前连接账户的转发入口和获准工具。Engine 向 App Server 暴露不含凭证的临时回环路径，拒绝未列入转发白名单的调用；没有直连第三方 URL、stdio 或私有插件加载。Manager 在实际转发前复验活跃轮次、调用人、授权包、账户和 Schema，供应商 API Key 或 OAuth 凭证保留在 Backend。回合结束注销工具入口，不重放结果未知的外部写调用。

接入范围是已经在 KIKO 上注册、能走上述能力包和 Backend HTTP 转发的资源；不继承用户私有的 Codex Skills、Apps、MCP 或环境凭证。
