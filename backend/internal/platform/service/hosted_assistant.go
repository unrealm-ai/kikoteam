package service

func NewAssistantDemoPackage(agent string) CapabilityPackage {
	rule := PackageConversationRule{Enabled: true, Mode: "inherit_with_blacklist", Allow: []UsageSelector{}, Deny: []UsageSelector{}}
	trigger := DefaultPackageTriggerScope()
	disable := false
	trigger.Enabled = &disable
	return CapabilityPackage{
		ID: NewID(), AgentID: agent, Name: "体验能力", Description: "使用固定样例体验任务处理，不访问真实业务系统。", Enabled: true, Version: 1, AssistantToolSet: "demo",
		Scope: PackageScope{Mode: "inherit_with_blacklist", AllowMemberIDs: []string{}, DenyMemberIDs: []string{}},
		ConversationScope: &PackageConversationScope{
			Private: rule, Group: PackageConversationRule{Enabled: false, Mode: "inherit_with_blacklist", Allow: []UsageSelector{}, Deny: []UsageSelector{}},
		},
		TriggerScope: trigger, WorkScope: &WorkScope{Mode: "allowlist", EmployeeIDs: []string{}}, Skills: []PackageSkill{}, Plugins: []PackagePlugin{},
	}
}

type AssistantEntry struct {
	LocalCodexOffer        string          `json:"local_codex_offer,omitempty"`
	AgentID                string          `json:"agent_id,omitempty"`
	Cards                  []AssistantCard `json:"cards"`
	Pending                bool            `json:"pending,omitempty"`
	OnboardingCollapsed    bool            `json:"onboarding_collapsed"`
	OnboardingResetVersion int64           `json:"onboarding_reset_version"`
}

type AssistantCard struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Input       string `json:"input"`
}

func AssistantCards() []AssistantCard {
	return []AssistantCard{
		{"complaints", "客诉太多，处理不过来？", "两单分开查，哪单先查清就先回报。", "有两单急客诉，能一起帮我跟进吗？ORD-1042 显示驿站代收，客户人就在驿站，但找不到包裹，在线等。ORD-1087 收到的型号不对，客户明早活动就要用。两单别互相等，哪单先有结果就先回我，每单都给我一段能原样发给客户的回复。没确认的补发和到货时间先别承诺，也别替我发。"},
		{"meeting", "会开完了，谁来跟进？", "把会上定的事往前推，找人补齐没人认领的待办。", "MEET-301 开完了，定下来的事还没人整体跟进。纪要和会后的讨论都在系统里，麻烦你接手看看现在到哪一步了。要是最紧要的一件事还缺负责人，就来问我由谁接手。我现在只来得及回一个名字。等我定了人，再把能直接发项目群的跟进清单给我。"},
		{"incident", "半夜支付成功率告警，没人管？", "没人盯着，助手接到告警后自己排查，恢复了再回报。", "【支付告警】北京时间 02:13，近 5 分钟支付成功率从 99.7% 掉到 93.2%，低于 95%，还在持续。告警 INC-207，失败请求 Trace ID：tr-pay-207-a81f。现在没人值守，先帮我把支付恢复，确认稳定后告诉我原因和恢复结果。"},
	}
}

type AssistantToolDescription struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}
