# CX 的技能与业务 MCP

本地登录与 Responses API 两种 CX 共用能力包装配。Skill 名录与读取入口和 Pi 相同。普通主对话和任务都从 Manager 读取当前获准资源；纯回报、仅确认、退回整改等受限轮次不额外挂载能力包资源。

- **Skill**：Pi、API CX、本机 CX 使用同一份 `available_skills` 目录，给出名称、说明和当前 Session 的 `skills/<名称>/SKILL.md` 绝对路径。文件内容不进目录，显式调用型 Skill 不自动列出。正文和引用文件使用 Runner `read`，脚本使用 Runner `bash_start`；不再提供单独的 `skill_read`。三者的链接都指向获准的固定版本，同名更换版本只改链接目标。CX 在现有 Runner 入口读取这些 Session 链接时仍逐次复核 Manager 授权、版本与路径；不会读别的 Session 的链接，不跟随技能包内符号链接。Pi 的读取和项目文件工具行为不变。更换版本不清理已经写入引擎历史的旧工具结果。
- **第三方 MCP**：只复用 Manager 为当前 Input 签发的，当前连接账户的转发入口和获准工具。Engine 向 App Server 暴露不含凭证的临时回环路径，拒绝未列入转发白名单的调用；没有直连第三方 URL、stdio 或私有插件加载。Manager 在实际转发前复验活跃轮次、调用人、授权包、账户和 Schema，供应商 API Key 或 OAuth 凭证保留在 Backend。回合结束注销工具入口，不重放结果未知的外部写调用。
- **群历史**：收到 Manager 的群历史授权时，CX 挂载列可读会话、读取消息和查询结果三项。是否能读取具体群、选定查询及分页仍由 Manager 复核，不给无会话授权的触发任务额外权限。
- **小红书 MCP**：只有取得 Manager 的小红书账号授权才挂载工具。保留查账号、评论和有会话时的发布范围，不改变发帖提案、审批或提交规则。调用沿用平台的 465 秒预算，分别传给 App Server 和 MCP 桥；工具发现仍用原短超时，其他 MCP 不延长，未知的写入结果不自动重放。

接入范围是已经在 KIKO 上注册、能走上述能力包和 Backend HTTP 转发的资源；不继承用户私有的 Codex Skills、Apps、MCP 或环境凭证。
